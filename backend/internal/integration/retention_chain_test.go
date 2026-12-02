//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/securepatrol/backend/internal/repository"
)

// Retention clearing chains every changed record in one transaction, and each append
// holds its site's head lock until commit. Records are therefore handled site by site, so
// two sites never hold each other up and a lock is taken once per batch (TAQ-57).
func TestRetentionClearingChainsSiteBySite(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	sites := []chainSite{chainSeed(t, pool, "ret order a"), chainSeed(t, pool, "ret order b"), chainSeed(t, pool, "ret order c")}
	// Interleaved on purpose: a, b, c, a, b, c ...
	for i := 0; i < 4; i++ {
		for _, s := range sites {
			att, sc := s.attendance(t, pool), s.scan(t, pool)
			if _, err := pool.Exec(ctx, `UPDATE attendance_records SET gps_lat = 1, gps_lng = 2 WHERE id = $1`, att); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, `UPDATE checkpoint_scans SET gps_lat = 1, gps_lng = 2 WHERE id = $1`, sc); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, c := range []struct {
		name string
		kind string
		run  func(time.Time) (int64, error)
	}{
		{"attendance", "attendance", func(cut time.Time) (int64, error) { return repository.ClearAttendanceGPS(ctx, pool, cut, 100000) }},
		{"scan", "scan", func(cut time.Time) (int64, error) { return repository.ClearScanGPS(ctx, pool, cut, 100000) }},
	} {
		var t0 time.Time
		if err := pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&t0); err != nil {
			t.Fatal(err)
		}
		n, err := c.run(time.Now().Add(time.Hour))
		if err != nil || n < 12 {
			t.Fatalf("%s: cleared %d (%v), want at least our 12", c.name, n, err)
		}
		rows, err := pool.Query(ctx, `SELECT site_id::text FROM record_chain WHERE kind = $1 AND created_at > $2 ORDER BY created_at, seq`, c.kind, t0)
		if err != nil {
			t.Fatal(err)
		}
		var order []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			order = append(order, s)
		}
		rows.Close()
		seen, switches := map[string]bool{}, 0
		for i, s := range order {
			if i > 0 && s != order[i-1] {
				switches++
			}
			seen[s] = true
		}
		if int(n) != len(order) || switches != len(seen)-1 {
			t.Errorf("%s: %d entries for %d sites switch site %d times, want %d (one run per site)", c.name, len(order), len(seen), switches, len(seen)-1)
		}
	}
	for _, s := range sites {
		wantValid(t, pool, s.site)
	}
}

// Two overlapping retention runs (a slow tick and the next one): every record is chained once, not twice.
func TestOverlappingRetentionRunsChainEachRecordOnce(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	s := chainSeed(t, pool, "ret overlap")
	for i := 0; i < 30; i++ {
		att := s.attendance(t, pool)
		if _, err := pool.Exec(ctx, `UPDATE attendance_records SET gps_lat = 1, gps_lng = 2 WHERE id = $1`, att); err != nil {
			t.Fatal(err)
		}
	}
	before := chainLen(t, pool, s.site)
	cut := time.Now().Add(time.Hour)
	done := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { _, err := repository.ClearAttendanceGPS(ctx, pool, cut, 100); done <- err }()
	}
	failed := 0
	for i := 0; i < 2; i++ {
		if err := <-done; err != nil {
			failed++ // a lock conflict aborts one run; the next tick retries it
		}
	}
	if failed == 2 {
		t.Fatal("both runs failed")
	}
	if got := chainLen(t, pool, s.site) - before; got != 30 {
		t.Fatalf("chained %d entries for 30 cleared records (%d run(s) failed), want exactly 30", got, failed)
	}
	wantValid(t, pool, s.site)
}
