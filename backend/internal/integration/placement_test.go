//go:build integration

package integration

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

// TAQ-30: a guard placed at a second site (another client's) works there, and
// neither side learns anything about the other. Uses realm2 and its own sites.

// limited is a web user of realm2 narrowed to some sites (token claim "sites").
func (r roster) limited(user, role string, sites ...string) string {
	return r.claims(realm2, user, map[string]any{"sites": sites}, role)
}

func (r roster) place(token, guard string, sites ...string) resp {
	if sites == nil {
		sites = []string{}
	}
	return r.do("PUT", "/api/v1/guards/"+guard+"/sites", token, "", map[string]any{"site_ids": sites})
}

// tablet registers a tablet and puts it on a site.
func (r roster) tablet(name, site string) string {
	tok := r.token(realm2, name, "securepatrol-tablet", "device")
	id := r.expect(r.do("POST", "/api/v1/device/register", tok, "", map[string]any{"name": name}), 200, "register").str("id")
	r.expect(r.do("PUT", "/api/v1/devices/"+id, r.admin, "", map[string]any{"status": "active", "site_id": site}), 200, "approve")
	return tok
}

func (r roster) onRoster(tablet, guard string) bool {
	res := r.expect(r.do("GET", "/api/v1/device/roster", tablet, "", nil), 200, "roster")
	return strings.Contains(string(res.raw), guard)
}

// siteIDs of a guard in a response.
func siteIDs(guard map[string]any) []string {
	out := []string{}
	list, _ := guard["site_ids"].([]any)
	for _, v := range list {
		out = append(out, v.(string))
	}
	return out
}

func TestGuardPlacement(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	r := roster{e, e.web(realm2, "pl-admin", "admin")}
	a := r.site("PL client A", "Asia/Jakarta")
	b := r.site("PL client B", "Asia/Jayapura")
	c := r.site("PL client C", "Asia/Jakarta")
	g := r.guard("PL guard", a)
	e.expect(r.do("PUT", "/api/v1/guards/"+g+"/pin", r.admin, "", map[string]any{"pin": "4826"}), 200, "pin")
	ta, tb, tc := r.tablet("pl-tab-a", a), r.tablet("pl-tab-b", b), r.tablet("pl-tab-c", c)

	night := time.Now().UTC().Truncate(24 * time.Hour).Add(96 * time.Hour)
	e.expect(r.shift(b, g, night, night.Add(8*time.Hour)), 400, "not placed yet")
	if r.onRoster(tb, g) {
		t.Fatal("B has the guard before the placement")
	}

	out := e.expect(r.place(r.admin, g, b, a), 200, "place at B") // the home site in the list is ignored
	if got := siteIDs(out.obj()); !slices.Equal(got, []string{a, b}) || out.str("site_id") != a {
		t.Fatalf("sites = %v home %s", got, out.str("site_id"))
	}
	for tab, want := range map[string]bool{ta: true, tb: true, tc: false} {
		if r.onRoster(tab, g) != want {
			t.Fatalf("roster: want %v", want)
		}
	}
	e.expect(e.do("POST", "/api/v1/device/guard-sessions", tc, "", map[string]any{"guard_id": g, "pin": "4826"}), 403, "PIN at C")
	e.expect(e.do("POST", "/api/v1/device/guard-sessions", tb, "", map[string]any{"guard_id": g, "pin": "4826"}), 200, "same PIN at B")
	e.expect(e.do("GET", "/api/v1/device/status", tc, g, nil), 403, "acting at C")
	status := e.expect(e.do("GET", "/api/v1/device/status", tb, g, nil), 200, "status at B")
	if strings.Contains(string(status.raw), a) {
		t.Fatalf("tablet of B learns site A: %s", status.raw)
	}

	// One roster over both sites, across time zones.
	e.expect(r.shift(a, g, night, night.Add(8*time.Hour)), 201, "night at A")
	r.overlap(r.shift(b, g, night.Add(7*time.Hour), night.Add(12*time.Hour)), "B while still at A")
	e.expect(r.shift(b, g, night.Add(8*time.Hour), night.Add(12*time.Hour)), 201, "B right after A")
	today := time.Now().UTC().Format("2006-01-02")
	e.expect(r.template(a, g, "08:00", "10:00", today, everyDay...), 201, "mornings at A (WIB)")
	r.overlap(r.template(b, g, "11:00", "12:00", today, everyDay...), "11:00 WIT is 09:00 WIB")
	e.expect(r.template(b, g, "12:00", "13:00", today, everyDay...), 201, "12:00 WIT is 10:00 WIB")

	// Hours worked count at the site they were worked at.
	month := time.Now().UTC().AddDate(0, -1, 0)
	day := time.Date(month.Year(), month.Month(), 10, 1, 0, 0, 0, time.UTC)
	for site, hours := range map[string]int{a: 8, b: 3} {
		start := day
		if site == b {
			start = day.Add(24 * time.Hour)
		}
		id := e.expect(r.shift(site, g, start, start.Add(time.Duration(hours)*time.Hour)), 201, "past shift").str("id")
		e.expect(r.do("PUT", "/api/v1/attendance/shifts/"+id+"/override", r.admin, "", map[string]any{
			"status": "present", "reason": "paper sheet",
			"clock_in_at": rfc(start), "clock_out_at": rfc(start.Add(time.Duration(hours) * time.Hour))}), 200, "override")
	}
	atB := r.limited("pl-sup-b", "supervisor", b)
	for site, want := range map[string]float64{a: 8, b: 3} {
		res := e.expect(r.do("GET", "/api/v1/reports/attendance/monthly?site_id="+site+"&month="+day.Format("2006-01"),
			r.admin, "", nil), 200, "recap")
		rows := res.obj()["rows"].([]any)
		if len(rows) != 1 || rows[0].(map[string]any)["total_hours"] != want {
			t.Fatalf("recap: %s, want %v hours", res.raw, want)
		}
	}

	// A user of B only: sees the guard, nothing of A, and cannot manage them.
	for _, path := range []string{"/api/v1/guards", "/api/v1/guards?site_id=" + b, "/api/v1/guards/" + g} {
		res := e.expect(r.do("GET", path, atB, "", nil), 200, path)
		if !strings.Contains(string(res.raw), g) || strings.Contains(string(res.raw), a) {
			t.Fatalf("%s as B: %s", path, res.raw)
		}
	}
	e.expect(r.do("GET", "/api/v1/guards?site_id="+a, atB, "", nil), 404, "A's guards")
	adminB := r.limited("pl-admin-b", "admin", b)
	e.expect(r.do("PUT", "/api/v1/guards/"+g, adminB, "", map[string]any{"name": "x", "site_id": b}), 403, "B edits")
	e.expect(r.do("PUT", "/api/v1/guards/"+g+"/pin", adminB, "", map[string]any{"pin": "5937"}), 403, "B sets the PIN")
	e.expect(r.place(adminB, g), 403, "B removes the placement")
	if res := e.expect(r.do("GET", "/api/v1/shifts?site_id="+b+"&from="+today+"&to="+
		time.Now().Add(240*time.Hour).Format("2006-01-02"), atB, "", nil), 200, "B's shifts"); strings.Contains(string(res.raw), a) {
		t.Fatalf("B's shift list names A: %s", res.raw)
	}

	// An admin of A only places nowhere else and keeps what it cannot see.
	adminA := r.limited("pl-admin-a", "admin", a)
	e.expect(r.place(adminA, g, c), 404, "a site outside the caller's view")
	e.expect(r.place(adminA, g), 200, "empty list from A")
	if !r.onRoster(tb, g) {
		t.Fatal("the placement at B, unseen by that admin, was removed")
	}
	adminC := r.limited("pl-admin-c", "admin", c)
	e.expect(r.do("GET", "/api/v1/guards/"+g, adminC, "", nil), 404, "unrelated site")
	e.expect(r.place(adminC, g, c), 404, "poach")
	if other := e.web(realm1, "pl-other", "admin"); e.do("GET", "/api/v1/guards/"+g, other, "", nil).status != 404 {
		t.Fatal("another realm sees the guard")
	}

	// Removing the placement closes B: tablet, templates and future shifts. History stays.
	e.expect(r.place(r.admin, g), 200, "remove")
	if r.onRoster(tb, g) {
		t.Fatal("still on B's roster")
	}
	if res := e.expect(e.do("GET", "/api/v1/device/status", tb, g, nil), 403, "acting at B"); res.str("code") != "guard_not_allowed" {
		t.Fatal(res.str("code"))
	}
	if n := r.count(`SELECT count(*) FROM shifts WHERE guard_id = $1 AND site_id = $2 AND start_time > now()`, g, b); n != 0 {
		t.Fatalf("%d future shifts left at B", n)
	}
	if n := r.count(`SELECT count(*) FROM shift_templates WHERE guard_id = $1 AND site_id = $2 AND active`, g, b); n != 0 {
		t.Fatal("template at B still active")
	}
	if n := r.count(`SELECT count(*) FROM attendance_records WHERE guard_id = $1 AND site_id = $2`, g, b); n != 1 {
		t.Fatal("attendance at B must stay")
	}
	if n := r.count(`SELECT count(*) FROM shifts WHERE guard_id = $1 AND site_id = $2 AND start_time > now()`, g, a); n == 0 {
		t.Fatal("A's roster must stay")
	}

	// Moving the home site to a placement turns it into the home.
	e.expect(r.place(r.admin, g, b), 200, "place again")
	moved := e.expect(r.do("PUT", "/api/v1/guards/"+g, r.admin, "", map[string]any{"name": "PL guard", "site_id": b}), 200, "move home")
	if got := siteIDs(moved.obj()); !slices.Equal(got, []string{b}) {
		t.Fatalf("after the move: %v", got)
	}
	var rows int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM guard_sites WHERE guard_id = $1`, g).Scan(&rows); err != nil || rows != 0 {
		t.Fatal(rows, err)
	}

	// Deactivated locations take no new placement.
	d := r.site("PL closed", "Asia/Jakarta")
	e.expect(r.do("PATCH", "/api/v1/sites/"+d+"/deactivate", r.admin, "", nil), 200, "deactivate")
	e.expect(r.place(r.admin, g, d), 409, "inactive site")
}
