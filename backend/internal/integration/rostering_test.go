//go:build integration

package integration

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"

	"github.com/securepatrol/backend/internal/db"
	"github.com/securepatrol/backend/internal/service"
)

// TAQ-30: one guard never has two shifts at the same time, whoever writes them.
// Uses realm2 and its own sites.

type roster struct {
	*env
	admin string
}

func (r roster) site(name, zone string) string {
	return r.expect(r.do("POST", "/api/v1/sites", r.admin, "", map[string]any{"name": name, "timezone": zone}), 201, name).str("id")
}

func (r roster) guard(name, site string) string {
	return r.expect(r.do("POST", "/api/v1/guards", r.admin, "", map[string]any{"name": name, "site_id": site}), 201, name).str("id")
}

func (r roster) shift(site, guard string, start, end time.Time) resp {
	return r.do("POST", "/api/v1/shifts", r.admin, "", map[string]any{
		"site_id": site, "guard_id": guard, "start_time": rfc(start), "end_time": rfc(end)})
}

func (r roster) template(site, guard, from, to, validFrom string, days ...int) resp {
	return r.do("POST", "/api/v1/shift-templates", r.admin, "", map[string]any{
		"site_id": site, "guard_id": guard, "start_time": from, "end_time": to, "weekdays": days, "valid_from": validFrom})
}

func (r roster) count(query string, args ...any) int {
	r.t.Helper()
	var n int
	if err := r.pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

func (r roster) overlap(res resp, what string) {
	r.t.Helper()
	if r.expect(res, 409, what).str("code") != "shift_overlap" {
		r.t.Fatalf("%s: code %q", what, res.str("code"))
	}
}

var everyDay = []int{1, 2, 3, 4, 5, 6, 7}

func TestShiftsNeverOverlap(t *testing.T) {
	e := newEnv(t)
	r := roster{e, e.web(realm2, "ro-admin", "admin")}
	site := r.site("RO one", "Asia/Jakarta")
	g := r.guard("RO guard", site)
	// 22:00-06:00 local, a night shift over the date line of the site.
	night := time.Now().UTC().Truncate(24 * time.Hour).Add(72*time.Hour + 15*time.Hour)
	first := e.expect(r.shift(site, g, night, night.Add(8*time.Hour)), 201, "night shift").str("id")

	r.overlap(r.shift(site, g, night, night.Add(8*time.Hour)), "same times")
	r.overlap(r.shift(site, g, night.Add(7*time.Hour), night.Add(15*time.Hour)), "starts before the night shift ends")
	r.overlap(r.shift(site, g, night.Add(-time.Hour), night.Add(9*time.Hour)), "around it")
	r.overlap(r.shift(site, g, night.Add(time.Hour), night.Add(2*time.Hour)), "inside it")
	next := e.expect(r.shift(site, g, night.Add(8*time.Hour), night.Add(16*time.Hour)), 201, "back to back").str("id")

	e.expect(r.do("PUT", "/api/v1/shifts/"+first, r.admin, "", map[string]any{
		"start_time": rfc(night.Add(-time.Hour)), "end_time": rfc(night.Add(8 * time.Hour))}), 200, "a shift may overlap its old self")
	r.overlap(r.do("PUT", "/api/v1/shifts/"+next, r.admin, "", map[string]any{
		"start_time": rfc(night), "end_time": rfc(night.Add(16 * time.Hour))}), "update into another shift")
	other := r.guard("RO other", site)
	e.expect(r.shift(site, other, night, night.Add(8*time.Hour)), 201, "another guard at the same time")
	r.overlap(r.do("PUT", "/api/v1/shifts/"+next, r.admin, "", map[string]any{"guard_id": other,
		"start_time": rfc(night.Add(time.Hour)), "end_time": rfc(night.Add(2 * time.Hour))}), "hand over to a busy guard")

	// Parallel requests: exactly one wins.
	at := night.Add(48 * time.Hour)
	status := make([]int, 8)
	var wg sync.WaitGroup
	for i := range status {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status[i] = r.shift(site, g, at.Add(time.Duration(i)*time.Minute), at.Add(8*time.Hour)).status
		}()
	}
	wg.Wait()
	created := 0
	for _, s := range status {
		if s == 201 {
			created++
		} else if s != 409 {
			t.Fatalf("parallel create: status %v", status)
		}
	}
	if created != 1 {
		t.Fatalf("parallel create: %v", status)
	}
}

func TestShiftTemplatesNeverOverlap(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	r := roster{e, e.web(realm2, "rt-admin", "admin")}
	site := r.site("RT one", "Asia/Jakarta")
	g := r.guard("RT guard", site)
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	day := func(n int) time.Time { return time.Now().In(loc).AddDate(0, 0, n) }
	ymd := func(n int) string { return day(n).Format("2006-01-02") }

	e.expect(r.template(site, g, "22:00", "06:00", ymd(0), 1), 201, "Monday nights")
	r.overlap(r.template(site, g, "05:00", "13:00", ymd(0), 2), "Tuesday morning runs into Monday night")
	r.overlap(r.template(site, g, "23:00", "23:30", ymd(60), 1), "collides only beyond the generated horizon")
	e.expect(r.template(site, g, "06:00", "14:00", ymd(0), 2), 201, "Tuesday after the night shift")

	// A one-off shift is the exception: the template skips that day.
	g2 := r.guard("RT guard 2", site)
	start := time.Date(day(3).Year(), day(3).Month(), day(3).Day(), 9, 0, 0, 0, loc)
	e.expect(r.shift(site, g2, start, start.Add(2*time.Hour)), 201, "one-off")
	res := e.expect(r.template(site, g2, "08:00", "16:00", ymd(0), everyDay...), 201, "daily template")
	if res.obj()["skipped_shifts"] != float64(1) {
		t.Fatalf("skipped_shifts = %v", res.obj()["skipped_shifts"])
	}
	tpl := res.obj()["template"].(map[string]any)["id"].(string)

	// An edited day stays; saving the template again does not double it.
	var edited string
	if err := e.pool.QueryRow(ctx, `SELECT id FROM shifts WHERE template_id = $1 ORDER BY start_time DESC LIMIT 1`,
		tpl).Scan(&edited); err != nil {
		t.Fatal(err)
	}
	late := time.Date(day(14).Year(), day(14).Month(), day(14).Day(), 10, 0, 0, 0, loc)
	e.expect(r.do("PUT", "/api/v1/shifts/"+edited, r.admin, "", map[string]any{
		"start_time": rfc(late), "end_time": rfc(late.Add(8 * time.Hour))}), 200, "move one day")
	res = e.expect(r.do("PUT", "/api/v1/shift-templates/"+tpl, r.admin, "", map[string]any{
		"guard_id": g2, "start_time": "08:00", "end_time": "16:00", "weekdays": everyDay, "valid_from": ymd(0)}), 200, "save template")
	if res.obj()["skipped_shifts"] != float64(2) {
		t.Fatalf("skipped_shifts after edit = %v", res.obj()["skipped_shifts"])
	}
	if _, _, err := service.GenerateAllShifts(ctx, e.pool); err != nil {
		t.Fatalf("generator: %v", err)
	}
	if n := r.count(`SELECT count(*) FROM shifts a JOIN shifts b ON b.guard_id = a.guard_id AND b.id > a.id
		AND b.start_time < a.end_time AND a.start_time < b.end_time WHERE a.guard_id IN ($1, $2)`, g, g2); n != 0 {
		t.Fatalf("%d overlapping pairs", n)
	}
}

// Leaving a site takes the roster there along, or it would block the new one
// and count the guard absent every day.
func TestGuardMoveClosesTheOldRoster(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	r := roster{e, e.web(realm2, "rm-admin", "admin")}
	a, b := r.site("RM a", "Asia/Jakarta"), r.site("RM b", "Asia/Jayapura")
	g := r.guard("RM guard", a)
	today := time.Now().UTC().Format("2006-01-02")
	e.expect(r.template(a, g, "08:00", "16:00", today, everyDay...), 201, "template at A")
	worked := time.Now().UTC().Add(-48 * time.Hour)
	past := e.expect(r.shift(a, g, worked, worked.Add(time.Hour)), 201, "past shift").str("id")

	e.expect(r.do("PUT", "/api/v1/guards/"+g, r.admin, "", map[string]any{"name": "RM guard", "site_id": b}), 200, "move to B")
	if n := r.count(`SELECT count(*) FROM shift_templates WHERE guard_id = $1 AND active`, g); n != 0 {
		t.Fatalf("%d active templates left at A", n)
	}
	if n := r.count(`SELECT count(*) FROM shifts WHERE guard_id = $1 AND start_time > now()`, g); n != 0 {
		t.Fatalf("%d future shifts left at A", n)
	}
	if n := r.count(`SELECT count(*) FROM shifts WHERE id = $1`, past); n != 1 {
		t.Fatal("past shift must stay")
	}
	e.expect(r.template(b, g, "08:00", "16:00", today, everyDay...), 201, "same hours at B")
	if _, _, err := service.GenerateAllShifts(ctx, e.pool); err != nil {
		t.Fatalf("generator: %v", err)
	}
}

// Migration 019 on a database that already overlaps and holds leftovers of a
// moved guard: it applies, cleans the future roster of the old site only, and
// the down script applies too.
func TestShiftOverlapMigration(t *testing.T) {
	ctx := context.Background()
	ownerExec(t, chainPool(t), `DROP DATABASE IF EXISTS roster_mig`, `CREATE DATABASE roster_mig`)
	migDSN := strings.Replace(dsn, "/postgres?", "/roster_mig?", 1)
	m, err := migrate.New("file://../../migrations", migDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.Migrate(18); err != nil {
		t.Fatal(err)
	}
	pool, err := db.New(ctx, migDSN, db.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `
		INSERT INTO sites (id, name) VALUES ('00000000-0000-0000-0000-00000000000a', 'old'),
		  ('00000000-0000-0000-0000-00000000000b', 'new');
		INSERT INTO guards (id, name, role, site_id) VALUES
		  ('00000000-0000-0000-0000-000000000001', 'moved', 'guard', '00000000-0000-0000-0000-00000000000b'),
		  ('00000000-0000-0000-0000-000000000002', 'siteless', 'guard', NULL);
		INSERT INTO shifts (guard_id, site_id, start_time, end_time)
		  VALUES ('00000000-0000-0000-0000-000000000002', '00000000-0000-0000-0000-00000000000a',
		    now() + interval '3 days', now() + interval '3 days 8 hours');
		INSERT INTO shift_templates (guard_id, site_id, start_time, end_time, weekdays, valid_from)
		  SELECT '00000000-0000-0000-0000-000000000001', id, '08:00', '16:00', '{1}', '2026-01-01' FROM sites;
		INSERT INTO shifts (guard_id, site_id, start_time, end_time)
		  SELECT '00000000-0000-0000-0000-000000000001', s.id, d, d + interval '8 hours'
		  FROM sites s, (VALUES (now() - interval '3 days'), (now() + interval '3 days')) AS t(d)`); err != nil {
		t.Fatal(err)
	}
	if err := m.Migrate(19); err != nil {
		t.Fatalf("overlapping data must not stop the upgrade: %v", err)
	}
	r := roster{env: &env{t: t, pool: pool}}
	for query, want := range map[string]int{
		`SELECT count(*) FROM shift_templates WHERE active AND site_id::text LIKE '%a'`:    0,
		`SELECT count(*) FROM shift_templates WHERE active AND site_id::text LIKE '%b'`:    1,
		`SELECT count(*) FROM shifts WHERE site_id::text LIKE '%a' AND start_time > now()`: 1, // the siteless guard's
		`SELECT count(*) FROM shifts WHERE site_id::text LIKE '%a' AND start_time < now()`: 1,
		`SELECT count(*) FROM shifts WHERE site_id::text LIKE '%b'`:                        2,
	} {
		if n := r.count(query); n != want {
			t.Errorf("%s = %d, want %d", query, n, want)
		}
	}
	for query, want := range map[string]int{
		`SELECT count(*) FROM roster_cleanup WHERE kind = 'shift'`:    1,
		`SELECT count(*) FROM roster_cleanup WHERE kind = 'template'`: 1,
	} {
		if n := r.count(query); n != want {
			t.Errorf("%s = %d, want %d", query, n, want)
		}
	}
	if err := m.Migrate(18); err != nil {
		t.Fatalf("down: %v", err)
	}
	// The runbook's restore statements work, and the record of them survives the down script.
	for _, q := range []string{
		`INSERT INTO shifts SELECT (jsonb_populate_record(NULL::shifts, data)).* FROM roster_cleanup WHERE kind = 'shift'`,
		`UPDATE shift_templates SET active = true WHERE id IN (SELECT (data->>'id')::uuid FROM roster_cleanup WHERE kind = 'template')`,
	} {
		if tag, err := pool.Exec(ctx, q); err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("%s: %v %v", q, tag, err)
		}
	}
	if err := m.Migrate(19); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// A one-off beyond the generated days must not silently take a template day:
// within them the same request is refused too.
func TestOneOffBeyondTheHorizonRespectsTemplates(t *testing.T) {
	e := newEnv(t)
	r := roster{e, e.web(realm2, "rh-admin", "admin")}
	site := r.site("RH one", "Asia/Jakarta")
	g := r.guard("RH guard", site)
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	e.expect(r.template(site, g, "08:00", "16:00", time.Now().In(loc).Format("2006-01-02"), everyDay...), 201, "daily")
	d := time.Now().In(loc).AddDate(0, 0, 20)
	at := func(hour int) time.Time { return time.Date(d.Year(), d.Month(), d.Day(), hour, 0, 0, 0, loc) }

	r.overlap(r.shift(site, g, at(10), at(11)), "inside a template day 20 days ahead")
	free := e.expect(r.shift(site, g, at(17), at(19)), 201, "after it").str("id")
	r.overlap(r.do("PUT", "/api/v1/shifts/"+free, r.admin, "", map[string]any{
		"start_time": rfc(at(15)), "end_time": rfc(at(19))}), "moved into the template day")
}

// A template day that gets no shift is shown on the template, whether a one-off
// caused it or two templates from before the rule.
func TestSkippedTemplateDaysAreVisible(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	r := roster{e, e.web(realm2, "rk-admin", "admin")}
	site := r.site("RK one", "Asia/Jakarta")
	g := r.guard("RK guard", site)
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	today := time.Now().In(loc).Format("2006-01-02")
	d := time.Now().In(loc).AddDate(0, 0, 3)
	start := time.Date(d.Year(), d.Month(), d.Day(), 9, 0, 0, 0, loc)
	e.expect(r.shift(site, g, start, start.Add(time.Hour)), 201, "one-off")
	e.expect(r.template(site, g, "08:00", "16:00", today, everyDay...), 201, "daily")

	skipped := func(startTime string) []string {
		t.Helper()
		res := e.expect(r.do("GET", "/api/v1/shift-templates?site_id="+site, r.admin, "", nil), 200, "templates")
		for _, v := range res.list() {
			tpl := v.(map[string]any)
			if tpl["start_time"] != startTime {
				continue
			}
			out := []string{}
			days, _ := tpl["skipped_days"].([]any)
			for _, day := range days {
				out = append(out, day.(string))
			}
			return out
		}
		t.Fatalf("no template at %s: %s", startTime, res.raw)
		return nil
	}
	if got := skipped("08:00"); len(got) != 1 || got[0] != d.Format("2006-01-02") {
		t.Fatalf("skipped_days = %v", got)
	}

	// A handover overlap entered before the rule: the later template stops generating.
	if _, err := e.pool.Exec(ctx, `INSERT INTO shift_templates (guard_id, site_id, start_time, end_time, weekdays, valid_from, created_at)
		VALUES ($1, $2, '15:00', '22:00', '{1,2,3,4,5,6,7}', $3, now() + interval '1 minute')`, g, site, today); err != nil {
		t.Fatal(err)
	}
	_, left, err := service.GenerateAllShifts(ctx, e.pool)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range left {
		found = found || (s.SiteID == site && s.GuardID == g && s.Days > 10)
	}
	if !found {
		t.Fatalf("generator does not report the skipped template: %+v", left)
	}
	if got := skipped("15:00"); len(got) < 10 {
		t.Fatalf("old overlapping template shows %d skipped days", len(got))
	}
}
