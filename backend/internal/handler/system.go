package handler

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/valyala/fasthttp"

	"github.com/securepatrol/backend/internal/repository"
	"github.com/securepatrol/backend/internal/service"
	"github.com/securepatrol/backend/internal/sysstatus"
)

// GET /system/status — what the install runs and how old its backups are
// (TAQ-37). Operator information: platform-admin only.
func (h *Handler) systemStatus(c *fiber.Ctx) error {
	backup, err := repository.GetBackupSummary(c.Context(), h.DB)
	if err != nil {
		return h.fail(c, err)
	}
	now := service.Now()
	running := sysstatus.Release(h.Cfg.AppVersion)
	// Not c.Context(): the HTTP client may keep it after fasthttp has reused it.
	latest := h.updates.Latest(c.UserContext())

	update := fiber.Map{}
	state, reason := sysstatus.Compare(running, latest.Tag)
	if latest.Reason != "" {
		state, reason = sysstatus.StateUnknown, latest.Reason
	}
	update["state"] = state
	if reason != "" {
		update["reason"] = reason
	}
	if latest.Tag != "" {
		update["latest"] = latest.Tag
	}
	if !latest.CheckedAt.IsZero() {
		update["checked_at"] = latest.CheckedAt.UTC()
	}
	version := fiber.Map{}
	if running != "" {
		version["running"] = running
	}
	backup.State = sysstatus.BackupState(backup.LastSuccessAt, backup.LastRun, now)
	return c.JSON(fiber.Map{
		"version": version,
		"update":  update,
		"backup":  backup,
		"offsite": sysstatus.ReadOffsite(h.Cfg.OffsiteStatusFile, now),
	})
}

// systemUpdate* handlers are the API half of TAQ-37 Part 2 (D-118). They drive
// the host-agent — a non-root systemd service outside Docker — by dropping
// single-field request files onto a bind-mounted directory and tailing the
// agent's per-run progress file for SSE. The gate is platform-admin realm +
// a fresh OTP sign-in (≤ 10 min); the chain itself is kernel-enforced file
// mode on /srv/garda-agent, not API credentials (design §2.1.3-2.1.4).
//
// This handler NEVER shells out, calls Docker or touches /opt/securepatrol.
// A compromised API container that smuggles extra JSON fields is ignored by
// the agent, which parses only {request_id, action, target, actor,
// requested_at} and refuses anything else.

// targetVersion matches the same regex cd-deploy.yml and the agent's
// verify.go use; re-validated here before any file is written so a
// malformed target never reaches the agent.
var targetVersion = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$`)

// updateRequest is the whole wire between the API and the agent. The agent
// parses only these fields and drops any extras (design §2.1.3).
type updateRequest struct {
	RequestID   string `json:"request_id"`
	Action      string `json:"action"` // "plan" | "apply"
	Target      string `json:"target,omitempty"`
	Actor       string `json:"actor"`
	RequestedAt string `json:"requested_at"`
}

// POST /system/update/plan {target:"vX.Y.Z"} → 201 {request_id}
func (h *Handler) systemUpdatePlan(c *fiber.Ctx) error {
	var body struct {
		Target string `json:"target"`
	}
	if err := parse(c, &body); err != nil {
		return h.fail(c, err)
	}
	target := strings.TrimSpace(body.Target)
	if !targetVersion.MatchString(target) {
		return h.fail(c, service.BadRequest("invalid_target", "target must match vX.Y.Z[-pre]"))
	}
	req := updateRequest{
		RequestID:   uuid.NewString(),
		Action:      "plan",
		Target:      target,
		Actor:       actor(c),
		RequestedAt: service.Now().UTC().Format(time.RFC3339),
	}
	if err := h.writeUpdateRequest(req); err != nil {
		return h.fail(c, err)
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"request_id": req.RequestID})
}

// POST /system/update/apply {request_id} → 202
func (h *Handler) systemUpdateApply(c *fiber.Ctx) error {
	var body struct {
		RequestID string `json:"request_id"`
	}
	if err := parse(c, &body); err != nil {
		return h.fail(c, err)
	}
	id, err := uuid.Parse(strings.TrimSpace(body.RequestID))
	if err != nil {
		return h.fail(c, service.BadRequest("invalid_request_id", "request_id must be a UUID"))
	}
	req := updateRequest{
		RequestID:   id.String(),
		Action:      "apply",
		Actor:       actor(c),
		RequestedAt: service.Now().UTC().Format(time.RFC3339),
	}
	if err := h.writeUpdateRequest(req); err != nil {
		return h.fail(c, err)
	}
	return c.Status(fiber.StatusAccepted).JSON(fiber.Map{"request_id": req.RequestID})
}

// writeUpdateRequest atomically drops a single-field request file into the
// bind-mounted requests directory. The file's basename encodes the action so
// the agent (inotify) can route without reading first. Writing via `.tmp` +
// rename ensures the agent never sees a half-written JSON file.
func (h *Handler) writeUpdateRequest(req updateRequest) error {
	dir := h.Cfg.UpdateRequestsDir
	if dir == "" {
		return errors.New("UPDATE_REQUESTS_DIR is not configured")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	name := req.RequestID + "." + req.Action + ".json"
	final := filepath.Join(dir, name)
	tmp := final + ".tmp"
	// Mode 0640: the agent runs as a separate system user that reads these
	// files via its membership in the api-group (design §2.1.4). Path is a
	// UUID + fixed action under a configured directory — no user input.
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640) // #nosec G302,G304
	if err != nil {
		return err
	}
	if err := json.NewEncoder(f).Encode(req); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, final)
}

// updateStreamPollInterval is the sleep between result-file re-opens when the
// agent has not yet created the file; keeps CPU low and SSE latency bounded.
const updateStreamPollInterval = 200 * time.Millisecond

// updateStreamTimeout bounds how long an SSE stays open without a terminal
// state line. Terminal states come from the agent's state machine
// (design §2.1.5): applied, rolled_back, failed_pull, failed_verify,
// failed_backup, needs_human.
const updateStreamTimeout = 30 * time.Minute

// terminalStates mirrors the host-agent's terminal states (design §2.1.5).
// A line whose "state" is any of these ends the SSE.
var terminalStates = map[string]struct{}{
	"applied": {}, "rolled_back": {}, "failed_pull": {}, "failed_verify": {},
	"failed_backup": {}, "needs_human": {},
}

// GET /system/update/stream?id=<request_id> — tail results/<id>.jsonl and
// forward every JSON line as an SSE "message" event. The stream ends on a
// terminal-state line, on the client disconnecting, or on updateStreamTimeout.
func (h *Handler) systemUpdateStream(c *fiber.Ctx) error {
	id, err := uuid.Parse(strings.TrimSpace(c.Query("id")))
	if err != nil {
		return h.fail(c, service.BadRequest("invalid_request_id", "id must be a UUID"))
	}
	if h.Cfg.UpdateResultsDir == "" {
		return h.fail(c, errors.New("UPDATE_RESULTS_DIR is not configured"))
	}
	path := filepath.Join(h.Cfg.UpdateResultsDir, id.String()+".jsonl")

	c.Set(fiber.HeaderContentType, "text/event-stream")
	c.Set(fiber.HeaderCacheControl, "no-cache")
	c.Set("X-Accel-Buffering", "no") // nginx: disable buffering on SSE

	ctx := c.UserContext()
	deadline := time.Now().Add(updateStreamTimeout)
	c.Context().SetBodyStreamWriter(fasthttp.StreamWriter(func(w *bufio.Writer) {
		tailResults(ctx, w, path, deadline)
	}))
	return nil
}

// tailResults streams each JSON line of a growing *.jsonl file as an SSE
// "data:" event. It is safe to open the file before the agent creates it: we
// retry with a short sleep, then keep the handle open and drain new bytes.
// A terminal "state" ends the stream so the browser's EventSource closes.
func tailResults(ctx context.Context, w *bufio.Writer, path string, deadline time.Time) {
	var f *os.File
	defer func() {
		if f != nil {
			_ = f.Close()
		}
	}()
	for f == nil {
		if ctx.Err() != nil || time.Now().After(deadline) {
			return
		}
		var err error
		// #nosec G304 -- path is <UUID>.jsonl under a configured directory.
		f, err = os.Open(path)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				fmt.Fprintf(w, "event: error\ndata: %s\n\n", jsonEscape(err.Error()))
				_ = w.Flush()
				return
			}
			time.Sleep(updateStreamPollInterval)
			continue
		}
	}
	r := bufio.NewReader(f)
	for {
		if ctx.Err() != nil || time.Now().After(deadline) {
			return
		}
		line, err := r.ReadString('\n')
		if len(line) > 0 {
			line = strings.TrimRight(line, "\r\n")
			if line != "" {
				fmt.Fprintf(w, "data: %s\n\n", line)
				if err := w.Flush(); err != nil {
					return
				}
				if isTerminal(line) {
					return
				}
			}
		}
		if err == nil {
			continue
		}
		if !errors.Is(err, io.EOF) {
			return
		}
		time.Sleep(updateStreamPollInterval)
	}
}

// isTerminal reports whether a result line encodes one of the state
// machine's terminal states (design §2.1.5).
func isTerminal(line string) bool {
	var probe struct {
		State string `json:"state"`
	}
	if err := json.Unmarshal([]byte(line), &probe); err != nil {
		return false
	}
	_, ok := terminalStates[probe.State]
	return ok
}

// jsonEscape returns s safe to embed as a single-line SSE data value.
func jsonEscape(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
