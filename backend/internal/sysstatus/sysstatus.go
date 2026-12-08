// Package sysstatus tells the operator what the install runs and how old its
// backups are (TAQ-37). It only reads; whatever it cannot know is "unknown".
package sysstatus

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Values of the "state" fields.
const (
	StateOK        = "ok"
	StateStale     = "stale"
	StateFailed    = "failed"
	StateNone      = "none" // nothing has succeeded yet
	StateUnknown   = "unknown"
	StateCurrent   = "current"
	StateAvailable = "available"
)

// Why the update state or the latest release is unknown.
const (
	ReasonDisabled    = "disabled"
	ReasonUnreachable = "unreachable"
	ReasonNoRelease   = "no_release"
	ReasonUnreleased  = "unreleased_build"
)

// StaleAfter is the daily schedule plus 2 h slack, as the BackupStale and
// OffsiteBackupStale alerts use.
const StaleAfter = 26 * time.Hour

// CheckStaleAfter is the monthly restic check plus some slack.
const CheckStaleAfter = 35 * 24 * time.Hour

// releaseTag is the tag format deploy.sh accepts.
var releaseTag = regexp.MustCompile(`^v(\d{1,9})\.(\d{1,9})\.(\d{1,9})(-[0-9A-Za-z.]+)?$`)

// Release returns v when it is a release number, else "" (a build made on the
// server is tagged "dev").
func Release(v string) string {
	if releaseTag.MatchString(v) {
		return v
	}
	return ""
}

// compareReleases orders two release tags; a pre-release sorts before its release.
func compareReleases(a, b string) int {
	pa, pb := releaseTag.FindStringSubmatch(a), releaseTag.FindStringSubmatch(b)
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(pa[i])
		y, _ := strconv.Atoi(pb[i])
		if x != y {
			return x - y
		}
	}
	switch {
	case pa[4] == pb[4]:
		return 0
	case pa[4] == "":
		return 1
	case pb[4] == "":
		return -1
	}
	return strings.Compare(pa[4], pb[4])
}

// Compare says whether latest is newer than running. Both are release tags or "".
func Compare(running, latest string) (state, reason string) {
	switch {
	case running == "":
		return StateUnknown, ReasonUnreleased
	case latest == "":
		return StateUnknown, ReasonNoRelease
	case compareReleases(latest, running) > 0:
		return StateAvailable, ""
	}
	return StateCurrent, ""
}

// Latest is the newest published release, or why it is not known.
type Latest struct {
	Tag       string
	Reason    string
	CheckedAt time.Time // zero when no check was made
}

// Checker asks for the repository's tags, at most every 6 h (10 min after a
// failure), and only when somebody asks. The request carries nothing about
// the install.
type Checker struct {
	URL string // GitHub "list tags" endpoint; empty = do not ask
	Now func() time.Time

	mu     sync.Mutex
	cached Latest
}

// Latest returns the cached answer or fetches a new one.
func (c *Checker) Latest(ctx context.Context) Latest {
	if c.URL == "" {
		return Latest{Reason: ReasonDisabled}
	}
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	ttl := 6 * time.Hour
	if c.cached.Reason == ReasonUnreachable {
		ttl = 10 * time.Minute
	}
	if !c.cached.CheckedAt.IsZero() && now().Sub(c.cached.CheckedAt) < ttl {
		return c.cached
	}
	tag, err := c.fetch(ctx)
	c.cached = Latest{Tag: tag, CheckedAt: now()}
	switch {
	case err != nil:
		c.cached.Reason = ReasonUnreachable
	case tag == "":
		c.cached.Reason = ReasonNoRelease
	}
	return c.cached
}

// fetch returns the highest stable release tag. A tag is not proof that its
// images were built: the CD workflow can fail after the tag exists.
func (c *Checker) fetch(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "garda-update-check")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("update check: HTTP %d", res.StatusCode)
	}
	var tags []struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&tags); err != nil {
		return "", err
	}
	var stable []string
	for _, t := range tags {
		if m := releaseTag.FindStringSubmatch(t.Name); m != nil && m[4] == "" {
			stable = append(stable, t.Name)
		}
	}
	if len(stable) == 0 {
		return "", nil
	}
	return slices.MaxFunc(stable, compareReleases), nil
}

// Offsite is the outcome of the off-site (restic) job.
type Offsite struct {
	State              string     `json:"state"`
	LastSuccessAt      *time.Time `json:"last_success_at,omitempty"`
	CheckState         string     `json:"check_state"` // monthly restic check: ok | stale | failed | unknown
	CheckLastSuccessAt *time.Time `json:"check_last_success_at,omitempty"`
}

// ReadOffsite reads the metrics file of infra/backup-offsite/offsite.sh. The
// script writes 0 both for "never ran" and "failed", so a 0 result counts as a
// failure only when an earlier run succeeded.
func ReadOffsite(path string, now time.Time) Offsite {
	out := Offsite{State: StateUnknown, CheckState: StateUnknown}
	f, err := os.Open(path) // #nosec G304 -- path from our own configuration
	if err != nil {
		return out
	}
	defer f.Close()
	m := map[string]int64{}
	sc := bufio.NewScanner(io.LimitReader(f, 64<<10))
	for sc.Scan() {
		if name, value, ok := strings.Cut(sc.Text(), " "); ok {
			if v, err := strconv.ParseInt(value, 10, 64); err == nil {
				m[name] = v
			}
		}
	}
	at := func(name string) *time.Time {
		if m[name] <= 0 {
			return nil
		}
		t := time.Unix(m[name], 0).UTC()
		return &t
	}
	result, ok := m["sp_offsite_backup_last_result"]
	if !ok || sc.Err() != nil {
		return out
	}
	out.LastSuccessAt = at("sp_offsite_backup_last_success_timestamp_seconds")
	switch {
	case out.LastSuccessAt == nil:
		out.State = StateNone
	case result != 1:
		out.State = StateFailed
	case now.Sub(*out.LastSuccessAt) > StaleAfter:
		out.State = StateStale
	default:
		out.State = StateOK
	}
	out.CheckLastSuccessAt = at("sp_offsite_check_last_success_timestamp_seconds")
	switch {
	case out.CheckLastSuccessAt == nil:
	case m["sp_offsite_check_last_result"] != 1:
		out.CheckState = StateFailed
	case now.Sub(*out.CheckLastSuccessAt) > CheckStaleAfter:
		out.CheckState = StateStale
	default:
		out.CheckState = StateOK
	}
	return out
}

// BackupState judges the database dumps from the newest success and the status
// of the newest finished run ("" = none finished).
func BackupState(lastSuccess *time.Time, lastRun string, now time.Time) string {
	switch {
	case lastRun == "failed":
		return StateFailed
	case lastSuccess == nil:
		return StateNone
	case now.Sub(*lastSuccess) > StaleAfter:
		return StateStale
	}
	return StateOK
}
