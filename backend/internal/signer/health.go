package signer

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/google/uuid"
)

// StateReport is what a read-only look at the high-water file found.
type StateReport struct {
	Rejected []Rejection
	// UnknownKeyAtKnownSite counts set-aside lines signed by a key the keyring does
	// not have, for a site that has a chain: a wiped keyring looks exactly like this.
	UnknownKeyAtKnownSite int
}

// CheckState reads the high-water file again, read-only and without replacing the
// signer's memory, and reports the lines that are not heads this signer wrote. A
// damaged file (hash link broken, not JSON) is an error. `signer run` calls it every
// tick: a forged line appended while the signer runs is otherwise seen only at the
// next start.
func (s *Signer) CheckState(ctx context.Context) (StateReport, error) {
	var rep StateReport
	keys, err := s.stateKeys(ctx)
	if err != nil {
		return rep, err
	}
	hw, err := LoadHighWaterVerified(s.State.path, keys)
	if err != nil {
		return rep, err
	}
	rep.Rejected = hw.RejectedDetail()
	// One query for all the sites named by unknown-key lines, however many lines a writer of
	// the volume adds.
	sites := distinctUnknownKeySites(rep.Rejected)
	known := map[string]bool{}
	if len(sites) > 0 {
		rows, err := s.DB.Query(ctx, `SELECT site_id::text FROM record_chain_heads WHERE site_id = ANY($1::uuid[])`, sites)
		if err != nil {
			return rep, fmt.Errorf("look up sites of set-aside lines: %w", err) // not "no known site": the health goes red
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return rep, err
			}
			known[id] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return rep, err
		}
	}
	for _, r := range rep.Rejected {
		if r.UnknownKey && known[strings.ToLower(r.SiteID)] {
			rep.UnknownKeyAtKnownSite++
		}
	}
	return rep, nil
}

// distinctUnknownKeySites are the valid, distinct site ids of the unknown-key lines (lower case).
func distinctUnknownKeySites(rs []Rejection) []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range rs {
		if !r.UnknownKey {
			continue
		}
		u, err := uuid.Parse(r.SiteID)
		if err != nil || seen[u.String()] {
			continue
		}
		seen[u.String()] = true
		out = append(out, u.String())
	}
	return out
}

// Health turns the reports of CheckState into the signer's health. The lines found
// at start were logged then and an operator has seen them by restarting; a line that
// appears while the signer runs, a damaged file, or lines signed by a key the keyring
// lacks (a wiped keyring) make the health red.
type Health struct {
	mu       sync.Mutex
	baseline int
	seen     int
	err      error
	unknown  int
}

// NewHealth starts from the lines found at start.
func NewHealth(atStart StateReport) *Health {
	return &Health{baseline: len(atStart.Rejected), seen: len(atStart.Rejected), unknown: atStart.UnknownKeyAtKnownSite}
}

// Observe records the newest report; it returns the lines that are new since the
// previous observation (to log them).
func (h *Health) Observe(rep StateReport, err error) []Rejection {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.err = err
	if err != nil {
		return nil
	}
	var fresh []Rejection
	if n := len(rep.Rejected); n > h.seen {
		fresh = rep.Rejected[h.seen:]
	}
	h.seen = len(rep.Rejected)
	h.unknown = rep.UnknownKeyAtKnownSite
	return fresh
}

// Problems lists what makes the signer unhealthy; empty = healthy.
func (h *Health) Problems() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	if h.err != nil {
		out = append(out, "high-water file cannot be read: "+h.err.Error())
	}
	if h.seen > h.baseline {
		out = append(out, fmt.Sprintf("%d line(s) were added to the high-water file since start that this signer did not write (set aside)", h.seen-h.baseline))
	}
	if h.unknown > 0 {
		out = append(out, fmt.Sprintf("%d high-water line(s) of known sites are signed by a key that is not in the keyring (keyring wiped?)", h.unknown))
	}
	return out
}

// RejectedAtStart is the number of lines set aside when the signer started (for the health body).
func (h *Health) RejectedAtStart() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.baseline
}
