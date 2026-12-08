package sysstatus

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

func TestUpdate(t *testing.T) {
	cases := []struct {
		running, latest      string
		state, reason, wantR string
	}{
		{"v1.2.0", "v1.3.0", "available", "", "v1.2.0"},
		{"v1.9.0", "v1.10.0", "available", "", "v1.9.0"}, // numeric, not text order
		{"v1.3.0", "v1.3.0", "current", "", "v1.3.0"},
		{"v1.4.0", "v1.3.0", "current", "", "v1.4.0"},
		{"v1.3.0-rc.1", "v1.3.0", "available", "", "v1.3.0-rc.1"},
		{"v1.3.0", "", "unknown", "no_release", "v1.3.0"},
		{"dev", "v1.3.0", "unknown", "unreleased_build", ""},
		{"", "v1.3.0", "unknown", "unreleased_build", ""},
	}
	for _, c := range cases {
		if got := Release(c.running); got != c.wantR {
			t.Errorf("Release(%q) = %q, want %q", c.running, got, c.wantR)
		}
		state, reason := Compare(Release(c.running), c.latest)
		if state != c.state || reason != c.reason {
			t.Errorf("Compare(%q, %q) = %s/%s, want %s/%s", c.running, c.latest, state, reason, c.state, c.reason)
		}
	}
}

func tagServer(t *testing.T, status int, body string, hits *int) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*hits++
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return s
}

func TestLatestIsTheHighestReleaseTagAndCached(t *testing.T) {
	hits := 0
	s := tagServer(t, 200, `[{"name":"v1.2.0"},{"name":"v1.10.1"},{"name":"v2.0.0-rc.1"},{"name":"nightly"},{"name":"v1.9.9"}]`, &hits)
	clock := now
	c := &Checker{URL: s.URL, Now: func() time.Time { return clock }}
	for range 2 {
		got := c.Latest(context.Background())
		if got.Tag != "v1.10.1" || got.Reason != "" || !got.CheckedAt.Equal(now) {
			t.Fatalf("Latest = %+v", got)
		}
	}
	clock = now.Add(7 * time.Hour)
	c.Latest(context.Background())
	if hits != 2 {
		t.Fatalf("hits = %d, want 2 (cached for 6 h)", hits)
	}
}

func TestLatestUnknown(t *testing.T) {
	hits := 0
	for name, c := range map[string]struct {
		status int
		body   string
		reason string
	}{
		"no tags":      {200, `[]`, "no_release"},
		"rate limited": {403, `{"message":"limit"}`, "unreachable"},
		"not json":     {200, `<html>`, "unreachable"},
	} {
		s := tagServer(t, c.status, c.body, &hits)
		got := (&Checker{URL: s.URL}).Latest(context.Background())
		if got.Tag != "" || got.Reason != c.reason {
			t.Errorf("%s: %+v, want reason %s", name, got, c.reason)
		}
	}
	if got := (&Checker{}).Latest(context.Background()); got.Reason != "disabled" || !got.CheckedAt.IsZero() {
		t.Errorf("no URL: %+v", got)
	}
}

// prom mirrors what infra/backup-offsite/offsite.sh writes.
func prom(t *testing.T, okAt int64, result int, checkAt int64, checkResult int) string {
	p := filepath.Join(t.TempDir(), "securepatrol_offsite.prom")
	i := func(v int64) string { return strconv.FormatInt(v, 10) }
	body := "# HELP sp_offsite_backup_last_success_timestamp_seconds Unix time.\n" +
		"# TYPE sp_offsite_backup_last_success_timestamp_seconds gauge\n" +
		"sp_offsite_backup_last_success_timestamp_seconds " + i(okAt) + "\n" +
		"sp_offsite_backup_last_result " + i(int64(result)) + "\n" +
		"sp_offsite_check_last_success_timestamp_seconds " + i(checkAt) + "\n" +
		"sp_offsite_check_last_result " + i(int64(checkResult)) + "\n"
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestOffsite(t *testing.T) {
	recent, old := now.Add(-9*time.Hour).Unix(), now.Add(-30*time.Hour).Unix()
	garbled := filepath.Join(t.TempDir(), "g.prom")
	if err := os.WriteFile(garbled, []byte("nonsense\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, path, state, check string
		success                  int64
	}{
		{"no file", filepath.Join(t.TempDir(), "absent"), "unknown", "unknown", 0},
		{"not configured", "", "unknown", "unknown", 0},
		{"garbled", garbled, "unknown", "unknown", 0},
		{"ok", prom(t, recent, 1, recent, 1), "ok", "ok", recent},
		{"stale", prom(t, old, 1, old, 0), "stale", "failed", old},
		{"last run failed", prom(t, recent, 0, 0, 0), "failed", "unknown", recent},
		{"check job stopped", prom(t, recent, 1, now.Add(-36*24*time.Hour).Unix(), 1), "ok", "stale", recent},
		{"last month's check", prom(t, recent, 1, now.Add(-34*24*time.Hour).Unix(), 1), "ok", "ok", recent},
		{"never succeeded", prom(t, 0, 0, 0, 0), "none", "unknown", 0},
	}
	for _, c := range cases {
		got := ReadOffsite(c.path, now)
		var at int64
		if got.LastSuccessAt != nil {
			at = got.LastSuccessAt.Unix()
		}
		if got.State != c.state || got.CheckState != c.check || at != c.success {
			t.Errorf("%s: %+v (success %d), want %s/%s %d", c.name, got, at, c.state, c.check, c.success)
		}
	}
}

func TestBackupState(t *testing.T) {
	recent, old := now.Add(-time.Hour), now.Add(-27*time.Hour)
	cases := []struct {
		success *time.Time
		lastRun string
		want    string
	}{
		{nil, "", "none"},
		{nil, "failed", "failed"},
		{&recent, "succeeded", "ok"},
		{&recent, "failed", "failed"},
		{&old, "succeeded", "stale"},
	}
	for _, c := range cases {
		if got := BackupState(c.success, c.lastRun, now); got != c.want {
			t.Errorf("BackupState(%v, %q) = %s, want %s", c.success, c.lastRun, got, c.want)
		}
	}
}
