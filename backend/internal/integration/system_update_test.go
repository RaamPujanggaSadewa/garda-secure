//go:build integration

package integration

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/securepatrol/backend/internal/config"
)

// TAQ-37 Part 2 PR 4 (D-118). Covers the four cases the task preamble lists:
// plan + apply happy path with audit-log writes, 403 while
// PLATFORM_ADMIN_REALMS is empty, 403 on a stale OTP (auth_time > window),
// and SSE forwarding of results/<id>.jsonl lines in order until the terminal
// state line closes the stream.
func TestSystemUpdateAPI(t *testing.T) {
	requestsDir := t.TempDir()
	resultsDir := t.TempDir()

	// Happy-path env: realm1 is the only platform-admin realm, OTP window is wide.
	e := newEnv(t, func(c *config.Config) {
		c.UpdateRequestsDir = requestsDir
		c.UpdateResultsDir = resultsDir
		c.UpdateFreshOTPWindow = 10 * time.Minute
	})
	// audit_log is append-only (D-031), so the suite's shared embedded
	// Postgres accumulates rows across re-runs. Compare deltas instead of
	// absolute counts so -count=N keeps working.
	planAuditBase := e.count(`SELECT COUNT(*) FROM audit_log WHERE action = 'POST /api/v1/system/update/plan' AND status_code = 201`)
	applyAuditBase := e.count(`SELECT COUNT(*) FROM audit_log WHERE action = 'POST /api/v1/system/update/apply' AND status_code = 202`)
	op := e.webOTP(realm1, "update-ops", time.Now(), "platform-admin")

	// — invalid target
	r := e.do("POST", "/api/v1/system/update/plan", op, "", map[string]any{"target": "1.2.3"})
	if r.status != 400 || r.str("code") != "invalid_target" {
		t.Fatalf("invalid target: %d %s", r.status, r.raw)
	}

	// — plan: 201, request_id, request file on disk, audit row written
	planResp := e.expect(e.do("POST", "/api/v1/system/update/plan", op, "", map[string]any{"target": "v1.4.0"}), 201, "plan").obj()
	reqID, _ := planResp["request_id"].(string)
	if reqID == "" {
		t.Fatalf("plan body = %v", planResp)
	}
	planFile := filepath.Join(requestsDir, reqID+".plan.json")
	raw, err := os.ReadFile(planFile)
	if err != nil {
		t.Fatalf("plan file missing: %v", err)
	}
	var planBody map[string]any
	if err := json.Unmarshal(raw, &planBody); err != nil {
		t.Fatalf("plan file not json: %v", err)
	}
	if planBody["action"] != "plan" || planBody["target"] != "v1.4.0" ||
		planBody["request_id"] != reqID || planBody["actor"] != realm1+"/update-ops" ||
		planBody["requested_at"] == nil {
		t.Fatalf("plan file body = %v", planBody)
	}
	if n := e.count(`SELECT COUNT(*) FROM audit_log WHERE action = 'POST /api/v1/system/update/plan' AND status_code = 201`); n-planAuditBase != 1 {
		t.Fatalf("plan 201 audit delta = %d", n-planAuditBase)
	}

	// — apply: 202, same request_id round-trips, second request file on disk
	applyResp := e.expect(e.do("POST", "/api/v1/system/update/apply", op, "", map[string]any{"request_id": reqID}), 202, "apply").obj()
	if applyResp["request_id"] != reqID {
		t.Fatalf("apply request_id = %v", applyResp["request_id"])
	}
	applyFile := filepath.Join(requestsDir, reqID+".apply.json")
	raw, err = os.ReadFile(applyFile)
	if err != nil {
		t.Fatalf("apply file missing: %v", err)
	}
	var applyBody map[string]any
	_ = json.Unmarshal(raw, &applyBody)
	if applyBody["action"] != "apply" || applyBody["request_id"] != reqID || applyBody["target"] != nil {
		t.Fatalf("apply file body = %v", applyBody)
	}
	if n := e.count(`SELECT COUNT(*) FROM audit_log WHERE action = 'POST /api/v1/system/update/apply' AND status_code = 202`); n-applyAuditBase != 1 {
		t.Fatalf("apply 202 audit delta = %d", n-applyAuditBase)
	}

	// — apply: invalid request_id
	bad := e.do("POST", "/api/v1/system/update/apply", op, "", map[string]any{"request_id": "not-a-uuid"})
	if bad.status != 400 || bad.str("code") != "invalid_request_id" {
		t.Fatalf("apply bad id: %d %s", bad.status, bad.raw)
	}

	// — SSE stream: forwards every line in order and closes on the terminal state
	stream := filepath.Join(resultsDir, reqID+".jsonl")
	lines := []string{
		`{"state":"planned","at":"2026-12-09T10:00:00Z"}`,
		`{"state":"pulling","at":"2026-12-09T10:00:05Z"}`,
		`{"state":"verifying","at":"2026-12-09T10:00:10Z"}`,
		`{"state":"applied","at":"2026-12-09T10:00:20Z","version":"v1.4.0"}`,
		`{"state":"after-terminal-should-not-appear"}`,
	}
	// A second goroutine writes lines after a small delay, mimicking the agent.
	go func() {
		f, ferr := os.Create(stream)
		if ferr != nil {
			return
		}
		defer f.Close()
		for i, l := range lines {
			if i > 0 {
				time.Sleep(50 * time.Millisecond)
			}
			_, _ = f.WriteString(l + "\n")
			_ = f.Sync()
		}
	}()

	// Collect SSE output with a short deadline; Fiber .Test streams the body.
	body := streamGet(t, e, op, "/api/v1/system/update/stream?id="+reqID, 3*time.Second)
	events := parseSSE(body)
	// Terminal line is included; the one written after it must not reach the client.
	wantPrefixes := []string{`{"state":"planned"`, `{"state":"pulling"`, `{"state":"verifying"`, `{"state":"applied"`}
	if len(events) < len(wantPrefixes) {
		t.Fatalf("SSE events = %d, want >= %d\n%s", len(events), len(wantPrefixes), body)
	}
	for i, prefix := range wantPrefixes {
		if !strings.HasPrefix(events[i], prefix) {
			t.Fatalf("SSE[%d] = %q, want prefix %q", i, events[i], prefix)
		}
	}
	for _, ev := range events {
		if strings.Contains(ev, "after-terminal-should-not-appear") {
			t.Fatalf("SSE did not stop on terminal state: %s", body)
		}
	}

	// — 403 while PLATFORM_ADMIN_REALMS is empty: an install that never set
	// PLATFORM_ADMIN_REALMS stays closed to web-triggered updates.
	empty := newEnv(t, func(c *config.Config) {
		c.PlatformAdminRealms = nil
		c.UpdateRequestsDir = t.TempDir()
		c.UpdateResultsDir = t.TempDir()
		c.UpdateFreshOTPWindow = 10 * time.Minute
	})
	opEmpty := empty.webOTP(realm1, "update-ops", time.Now(), "platform-admin")
	denied := empty.do("POST", "/api/v1/system/update/plan", opEmpty, "", map[string]any{"target": "v1.4.0"})
	if denied.status != 403 || denied.str("code") != "platform_admin_required" {
		t.Fatalf("empty realms: %d %s", denied.status, denied.raw)
	}

	// — 403 on a stale OTP (> window): token carries auth_time older than the
	// window; even a valid platform-admin JWT is refused.
	stale := e.webOTP(realm1, "update-ops", time.Now().Add(-30*time.Minute), "platform-admin")
	r2 := e.do("POST", "/api/v1/system/update/plan", stale, "", map[string]any{"target": "v1.4.0"})
	if r2.status != 403 || r2.str("code") != "fresh_otp_required" {
		t.Fatalf("stale OTP: %d %s", r2.status, r2.raw)
	}
	// — 403 when the token carries no auth_time at all.
	noOTP := e.web(realm1, "update-ops", "platform-admin")
	r3 := e.do("POST", "/api/v1/system/update/plan", noOTP, "", map[string]any{"target": "v1.4.0"})
	if r3.status != 403 || r3.str("code") != "fresh_otp_required" {
		t.Fatalf("no auth_time: %d %s", r3.status, r3.raw)
	}
}

// webOTP mints a web-client JWT that also carries auth_time, so the fresh-OTP
// gate on /system/update/* considers the sign-in recent. `at` is the time of
// primary authentication.
func (e *env) webOTP(realm, sub string, at time.Time, roles ...string) string {
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": issuer + realm, "sub": sub, "preferred_username": sub,
		"azp": "securepatrol-web", "typ": "Bearer",
		"exp": time.Now().Add(time.Hour).Unix(), "auth_time": at.Unix(),
		"roles": roles,
	})
	tok.Header["kid"] = "k1"
	s, err := tok.SignedString(e.key)
	if err != nil {
		e.t.Fatal(err)
	}
	return s
}

// streamGet runs an SSE request through the Fiber test server and collects
// the body up to `timeout`. Fiber's app.Test blocks until the handler
// returns, which SetBodyStreamWriter guarantees once the terminal line is
// written. A deadline keeps a bug in the handler from hanging the test run.
func streamGet(t *testing.T, e *env, token, path string, timeout time.Duration) string {
	t.Helper()
	done := make(chan string, 1)
	errc := make(chan error, 1)
	go func() {
		r := e.doH("GET", path, token, "", nil, nil)
		if r.status != 200 {
			errc <- &sseErr{status: r.status, raw: r.raw}
			return
		}
		done <- string(r.raw)
	}()
	select {
	case body := <-done:
		return body
	case err := <-errc:
		t.Fatalf("stream get: %v", err)
	case <-time.After(timeout):
		t.Fatalf("stream get %s timed out after %s", path, timeout)
	}
	return ""
}

type sseErr struct {
	status int
	raw    []byte
}

func (e *sseErr) Error() string { return "stream: status " + itoa(e.status) + " " + string(e.raw) }

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	buf := [20]byte{}
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// parseSSE pulls the "data:" payloads out of an SSE body in their arrival
// order. Multi-line events are not produced by this handler so we do not
// reconstruct them.
func parseSSE(body string) []string {
	var out []string
	for _, chunk := range strings.Split(body, "\n\n") {
		for _, line := range strings.Split(chunk, "\n") {
			if strings.HasPrefix(line, "data: ") {
				out = append(out, strings.TrimPrefix(line, "data: "))
			}
		}
	}
	return out
}

