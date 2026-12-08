//go:build integration

package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/securepatrol/backend/internal/config"
)

// TAQ-37: the install's version and backups are operator information. A client
// company's admin must not see them, whatever realm they are in.
func TestSystemStatus(t *testing.T) {
	tags := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"name":"v1.4.0"},{"name":"v1.3.0"}]`))
	}))
	t.Cleanup(tags.Close)
	copied := time.Now().Add(-3 * time.Hour).Unix()
	file := filepath.Join(t.TempDir(), "securepatrol_offsite.prom")
	if err := os.WriteFile(file, []byte("sp_offsite_backup_last_success_timestamp_seconds "+strconv.FormatInt(copied, 10)+
		"\nsp_offsite_backup_last_result 1\nsp_offsite_check_last_success_timestamp_seconds 0\nsp_offsite_check_last_result 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, func(c *config.Config) {
		c.AppVersion, c.UpdateCheckURL, c.OffsiteStatusFile = "v1.3.0", tags.URL, file
	})
	const path = "/api/v1/system/status"

	for who, token := range map[string]string{
		"realm admin":      e.web(realm1, "st-admin", "admin"),
		"supervisor":       e.web(realm1, "st-sup", "supervisor"),
		"hr":               e.web(realm1, "st-hr", "hr"),
		"client user":      e.web(realm1, "st-client", "client-readonly"),
		"other realm op":   e.web(realm2, "st-op2", "platform-admin"),
		"tablet with role": e.token(realm1, "st-tab", "securepatrol-tablet", "platform-admin", "device"),
	} {
		r := e.do("GET", path, token, "", nil)
		if r.status != 403 || r.str("code") != "platform_admin_required" || strings.Contains(string(r.raw), "v1.3.0") {
			t.Errorf("%s: %d %s, want 403 platform_admin_required", who, r.status, r.raw)
		}
	}
	e.expect(e.do("GET", path, "", "", nil), 401, "no token")

	if _, err := e.pool.Exec(context.Background(), `DELETE FROM backups`); err != nil {
		t.Fatal(err)
	}
	op := e.web(realm1, "st-op", "platform-admin")
	get := func() map[string]any { return e.expect(e.do("GET", path, op, "", nil), 200, "status").obj() }
	sec := func(o map[string]any, k string) map[string]any { return o[k].(map[string]any) }

	got := get()
	if v := sec(got, "version"); v["running"] != "v1.3.0" {
		t.Errorf("version = %v", v)
	}
	if u := sec(got, "update"); u["state"] != "available" || u["latest"] != "v1.4.0" || u["checked_at"] == nil {
		t.Errorf("update = %v", u)
	}
	if b := sec(got, "backup"); b["state"] != "none" || b["last_success_at"] != nil {
		t.Errorf("backup without any run = %v", b)
	}
	if o := sec(got, "offsite"); o["state"] != "ok" || o["last_success_at"] == nil || o["check_state"] != "unknown" {
		t.Errorf("offsite = %v", o)
	}

	// A success followed by a failure: the failure shows, the success is kept.
	if _, err := e.pool.Exec(context.Background(), `
		INSERT INTO backups (object_key, trigger, status, size_bytes, keycloak_object_key, created_at, finished_at)
		VALUES ('postgres/ok.dump', 'scheduled', 'succeeded', 4096, 'keycloak/ok.dump', now() - interval '2 hours', now() - interval '2 hours'),
		       ('postgres/bad.dump', 'manual', 'failed', NULL, NULL, now() - interval '1 hour', now() - interval '1 hour'),
		       ('postgres/next.dump', 'manual', 'pending', NULL, NULL, now(), NULL)`); err != nil {
		t.Fatal(err)
	}
	b := sec(get(), "backup")
	if b["state"] != "failed" || b["last_success_at"] == nil || b["size_bytes"] != float64(4096) ||
		b["includes_login_db"] != true || b["last_failure_at"] == nil {
		t.Errorf("backup = %v", b)
	}

	// Nothing configured: every part says it does not know.
	bare := newEnv(t)
	got = bare.expect(bare.do("GET", path, bare.web(realm1, "st-op", "platform-admin"), "", nil), 200, "bare").obj()
	if v := sec(got, "version"); v["running"] != nil {
		t.Errorf("version of an unnumbered build = %v", v)
	}
	if u := sec(got, "update"); u["state"] != "unknown" || u["reason"] != "disabled" || u["latest"] != nil {
		t.Errorf("update = %v", u)
	}
	if o := sec(got, "offsite"); o["state"] != "unknown" {
		t.Errorf("offsite = %v", o)
	}
}
