//go:build integration

package integration

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/securepatrol/backend/internal/config"
	"github.com/securepatrol/backend/internal/service"
)

// rosterEntry is the guard's line on a tablet's roster, or nil.
func (r roster) rosterEntry(tablet, guard string) map[string]any {
	res := r.expect(r.do("GET", "/api/v1/device/roster", tablet, "", nil), 200, "roster")
	for _, v := range res.obj()["guards"].([]any) {
		if g := v.(map[string]any); g["id"] == guard {
			return g
		}
	}
	return nil
}

// TAQ-66: an SOS is never refused for a guard who is on a shift, also when
// their home realm's admin, who cannot see that shift, deactivates them.
// Everything else stays refused.
func TestDeactivatedGuardOnShift(t *testing.T) {
	e := clientsEnv(t, func(c *config.Config) { c.VendorRealm = realm3 })
	vendor := roster{e, e.web(realm3, "td-vendor", "admin")}
	home := roster{e, e.web(realm4, "td-home", "admin")}
	homeSite := home.site("TD home", "Asia/Jakarta")
	away := vendor.site("TD away", "Asia/Jayapura")
	tablet := func(realm string, admin roster, name, site string) string {
		tok := e.token(realm, name, "securepatrol-tablet", "device")
		id := e.expect(e.do("POST", "/api/v1/device/register", tok, "", map[string]any{"name": name}), 200, "register").str("id")
		e.expect(e.do("PUT", "/api/v1/devices/"+id, admin.admin, "", map[string]any{"status": "active", "site_id": site}), 200, "approve")
		return tok
	}
	atHome, atAway := tablet(realm4, home, "td-tab-home", homeSite), tablet(realm3, vendor, "td-tab-away", away)
	run := uuid.NewString()[:8]
	rcptHome, rcptAway := "home-"+run+"@example.com", "away-"+run+"@example.com"
	for admin, rule := range map[string][2]string{home.admin: {homeSite, rcptHome}, vendor.admin: {away, rcptAway}} {
		e.expect(e.do("POST", "/api/v1/notifications/rules", admin, "", map[string]any{
			"site_id": rule[0], "event_type": "sos", "channel": "email", "recipient": rule[1]}), 201, "sos rule")
	}
	// The database is shared and the push test runs a real worker: queued SOS
	// e-mails left behind would hold up its SOS lane (SMTP timeouts).
	t.Cleanup(func() {
		ownerExec(t, e.pool, `DELETE FROM notification_log WHERE recipient IN ('`+rcptHome+`', '`+rcptAway+`')`)
	})
	placed := func(name string) string {
		g := home.guard(name, homeSite)
		e.expect(home.do("PUT", "/api/v1/guards/"+g+"/pin", home.admin, "", map[string]any{"pin": "4826"}), 200, "pin")
		e.expect(vendor.place(vendor.admin, g, away), 200, "place")
		return g
	}
	deactivate := func(g, name string) {
		t.Helper()
		e.expect(home.do("PUT", "/api/v1/guards/"+g, home.admin, "", map[string]any{
			"name": name, "site_id": homeSite, "status": "inactive"}), 200, "deactivate")
	}
	sos := func(tab, g string, body map[string]any) resp { return e.do("POST", "/api/v1/sos", tab, g, body) }
	refused := func(res resp, what string) {
		t.Helper()
		if e.expect(res, 403, what).str("code") != "guard_not_allowed" {
			t.Fatalf("%s: %s", what, res.raw)
		}
	}
	// notified is who the alert's deliveries go to.
	notified := func(alert string) []string {
		t.Helper()
		out := []string{}
		for _, rcpt := range []string{rcptHome, rcptAway} {
			if vendor.count(`SELECT count(*) FROM notification_log WHERE dedupe_key LIKE 'sos:' || $1 || '|%' AND recipient = $2`, alert, rcpt) > 0 {
				out = append(out, rcpt)
			}
		}
		return out
	}
	now := time.Now().UTC().Truncate(time.Second)

	// On shift right now: one has clocked in, the other not yet.
	live, due := placed("TD live"), placed("TD due")
	e.expect(vendor.shift(away, live, now.Add(-time.Hour), now.Add(3*time.Hour)), 201, "running shift")
	e.expect(vendor.shift(away, due, now.Add(-time.Hour), now.Add(3*time.Hour)), 201, "running shift")
	record := e.expect(e.do("POST", "/api/v1/attendance/clock-in", atAway, live, map[string]any{}), 201, "clock in").str("id")
	token := e.loginGuard(atAway, live, "4826")
	deactivate(live, "TD live")
	deactivate(due, "TD due")

	for _, g := range []string{live, due} {
		res := e.expect(sos(atAway, g, map[string]any{}), 201, "SOS on shift after deactivation")
		if got := notified(res.str("id")); !slices.Equal(got, []string{rcptAway}) {
			t.Fatalf("SOS notified %v", got)
		}
		// The tablet still lists them, so the lock screen has their SOS button, but without a PIN.
		if entry := vendor.rosterEntry(atAway, g); entry == nil || entry["pin_hash"] != nil {
			t.Fatalf("roster entry on shift: %v", entry)
		}
		refused(e.do("POST", "/api/v1/device/guard-sessions", atAway, "", map[string]any{"guard_id": g, "pin": "4826"}), "sign-in")
		refused(e.do("GET", "/api/v1/device/status", atAway, g, nil), "acting")
		refused(e.do("POST", "/api/v1/incidents", atAway, g, map[string]any{"category": "other", "severity": "low", "description": "x"}), "report")
		// Not on a shift at home: refused there, and gone from that roster.
		refused(sos(atHome, g, map[string]any{}), "SOS at a site without a shift")
		if home.rosterEntry(atHome, g) != nil {
			t.Fatal("on the home roster")
		}
	}
	res := e.expect(e.doH("POST", "/api/v1/sos", atAway, live, map[string]any{}, map[string]string{"X-Guard-Token": token}), 201,
		"SOS with the token from before the deactivation")
	if got := notified(res.str("id")); !slices.Equal(got, []string{rcptAway}) {
		t.Fatalf("SOS notified %v", got)
	}
	refused(e.do("POST", "/api/v1/attendance/clock-in", atAway, due, map[string]any{}), "clock-in")
	e.expect(e.do("POST", "/api/v1/attendance/clock-out", atAway, due, map[string]any{}), 409, "clock-out without a clock-in")

	// The clock-out closes the shift; after it the guard is refused like any other.
	out := rfc(time.Now().Add(time.Second)) // after the clock-in, whole seconds
	closing := map[string]any{"attendance_id": record, "clock_out_at": out}
	e.expect(e.do("POST", "/api/v1/attendance/clock-out", atAway, live, closing), 200, "clock out")
	e.expect(e.do("POST", "/api/v1/attendance/clock-out", atAway, live, closing), 200, "retry of the clock-out")
	time.Sleep(1100 * time.Millisecond) // times are whole seconds
	refused(sos(atAway, live, map[string]any{}), "SOS after the clock-out")
	if vendor.rosterEntry(atAway, live) != nil {
		t.Fatal("still on the roster after the clock-out")
	}

	// Offline: queued during yesterday's shift, uploaded after the deactivation.
	off := placed("TD offline")
	start, end := now.Add(-30*time.Hour), now.Add(-22*time.Hour)
	e.expect(vendor.shift(away, off, start, end), 201, "yesterday")
	e.expect(e.do("POST", "/api/v1/attendance/clock-in", atAway, off, map[string]any{"clock_in_at": rfc(start)}), 201, "clock in")
	deactivate(off, "TD offline")
	alert := map[string]any{"id": uuid.NewString(), "fired_at": rfc(start.Add(2 * time.Hour))}
	res = e.expect(sos(atAway, off, alert), 201, "queued SOS")
	if got := notified(res.str("id")); !slices.Equal(got, []string{rcptAway}) {
		t.Fatalf("queued SOS notified %v", got)
	}
	e.expect(sos(atAway, off, alert), 200, "retry of the queued SOS")
	e.expect(e.do("POST", "/api/v1/attendance/clock-out", atAway, off, map[string]any{"clock_out_at": rfc(end)}), 200, "queued clock-out")
	refused(sos(atAway, off, map[string]any{"fired_at": rfc(end.Add(5 * time.Hour))}), "queued SOS from after the shift")
	refused(sos(atAway, off, map[string]any{}), "SOS today")
	if vendor.rosterEntry(atAway, off) != nil {
		t.Fatal("on the roster without a shift now")
	}

	// Still clocked in after the shift's window: on duty until the clock-out.
	late := placed("TD overstay")
	e.expect(vendor.shift(away, late, now.Add(-12*time.Hour), now.Add(-3*time.Hour)), 201, "ended shift")
	e.expect(e.do("POST", "/api/v1/attendance/clock-in", atAway, late, map[string]any{"clock_in_at": rfc(now.Add(-12 * time.Hour))}), 201, "clock in")
	deactivate(late, "TD overstay")
	e.expect(sos(atAway, late, map[string]any{}), 201, "SOS while still clocked in")

	// Deactivated with no shift: refused as before.
	idle := placed("TD idle")
	e.expect(vendor.shift(away, idle, now.Add(48*time.Hour), now.Add(56*time.Hour)), 201, "later shift")
	deactivate(idle, "TD idle")
	refused(sos(atAway, idle, map[string]any{}), "SOS without a shift")
	refused(e.do("POST", "/api/v1/attendance/clock-out", atAway, idle, map[string]any{}), "clock-out without a shift")
	if vendor.rosterEntry(atAway, idle) != nil {
		t.Fatal("deactivated without a shift, still on the roster")
	}
}

// TAQ-66 review: without a clock-in a deactivated guard counts for shifts that
// start no later than 24 hours after the deactivation. Time is simulated by
// moving the recorded deactivation into the past.
func TestDeactivationEndsTheSchedule(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	r := roster{e, e.web(realm2, "de-admin", "admin")}
	a := r.site("DE home", "Asia/Jakarta")
	b := r.site("DE other", "Asia/Jakarta")
	atA, atB := r.tablet("de-tab-a", a), r.tablet("de-tab-b", b)
	setStatus := func(g, name, status string) {
		t.Helper()
		e.expect(r.do("PUT", "/api/v1/guards/"+g, r.admin, "", map[string]any{"name": name, "site_id": a, "status": status}), 200, status)
	}
	deactivated := func(g string, ago time.Duration) {
		t.Helper()
		setStatus(g, "DE gone", "inactive")
		ownerExec(t, e.pool, fmt.Sprintf(`UPDATE guards SET deactivated_at = now() - interval '%d minutes' WHERE id = '%s'`,
			int(ago.Minutes()), g))
	}
	sos := func(tab, g string, body map[string]any) resp { return e.do("POST", "/api/v1/sos", tab, g, body) }
	counts := func(tab, g, what string) {
		t.Helper()
		e.expect(sos(tab, g, map[string]any{}), 201, what)
		if entry := r.rosterEntry(tab, g); entry == nil || entry["pin_hash"] != nil {
			t.Fatalf("%s: roster entry %v", what, entry)
		}
	}
	refused := func(tab, g, what string) {
		t.Helper()
		if res := e.expect(sos(tab, g, map[string]any{}), 403, what); res.str("code") != "guard_not_allowed" {
			t.Fatalf("%s: %s", what, res.raw)
		}
		if r.rosterEntry(tab, g) != nil {
			t.Fatalf("%s: on the roster", what)
		}
	}
	now := time.Now().UTC().Truncate(time.Second)

	soon := r.guard("DE soon", a)
	e.expect(r.shift(a, soon, now.Add(10*time.Minute), now.Add(4*time.Hour)), 201, "starts in 10 minutes")
	setStatus(soon, "DE soon", "inactive")
	counts(atA, soon, "shift about to start")

	past := r.guard("DE past", a)
	e.expect(r.shift(a, past, now.Add(-30*time.Hour), now.Add(-22*time.Hour)), 201, "yesterday, no clock-in")
	setStatus(past, "DE past", "inactive")
	e.expect(sos(atA, past, map[string]any{"fired_at": rfc(now.Add(-28 * time.Hour))}), 201, "queued SOS from before the deactivation")

	double := r.guard("DE double", a)
	e.expect(r.shift(a, double, now.Add(-9*time.Hour), now.Add(-time.Hour)), 201, "first shift")
	e.expect(r.shift(a, double, now.Add(-time.Hour), now.Add(7*time.Hour)), 201, "back to back")
	deactivated(double, 5*time.Hour) // during the first one
	counts(atA, double, "back-to-back shift")

	across := r.guard("DE across", a)
	e.expect(r.place(r.admin, across, b), 200, "place")
	e.expect(r.shift(b, across, now.Add(-time.Hour), now.Add(7*time.Hour)), 201, "later the same day elsewhere")
	deactivated(across, 10*time.Hour)
	counts(atB, across, "same day at another site")
	refused(atA, across, "no shift at home")

	beyond := r.guard("DE beyond", a)
	e.expect(r.shift(a, beyond, now.Add(-time.Hour), now.Add(7*time.Hour)), 201, "a day and more later")
	deactivated(beyond, 26*time.Hour)
	refused(atA, beyond, "shift starting 25 hours after the deactivation")
	setStatus(beyond, "DE renamed", "inactive")
	refused(atA, beyond, "after editing the deactivated guard")
	setStatus(beyond, "DE beyond", "active")
	e.expect(sos(atA, beyond, map[string]any{}), 201, "active again")

	// A template of a deactivated guard: editing or deleting it keeps the shifts
	// that still count, removes the later ones and generates none.
	jakarta := mustLoc(t, "Asia/Jakarta")
	begin := now.In(jakarta).Add(10 * time.Minute)
	from, to, today := begin.Format("15:04"), begin.Add(4*time.Hour).Format("15:04"), now.In(jakarta).Format("2006-01-02")
	patterned := r.guard("DE patterned", a)
	tpl := e.expect(r.template(a, patterned, from, to, today, everyDay...), 201, "template").obj()["template"].(map[string]any)["id"].(string)
	shifts := func(g, cond string) int {
		return r.count(`SELECT count(*) FROM shifts WHERE guard_id = $1 AND `+cond, g)
	}
	const inside, later = `start_time <= now() + interval '23 hours'`, `start_time > now() + interval '25 hours'`
	if shifts(patterned, inside) != 1 || shifts(patterned, later) == 0 {
		t.Fatal("expected one shift today and more later")
	}
	setStatus(patterned, "DE patterned", "inactive")
	if _, _, err := service.GenerateAllShifts(ctx, e.pool); err != nil {
		t.Fatal(err)
	}
	counts(atA, patterned, "generated shift about to start")

	edit := func(guard, end string) resp {
		return e.expect(r.do("PUT", "/api/v1/shift-templates/"+tpl, r.admin, "", map[string]any{
			"guard_id": guard, "start_time": from, "end_time": end, "weekdays": everyDay, "valid_from": today}), 200, "edit template")
	}
	res := edit(patterned, begin.Add(5*time.Hour).Format("15:04"))
	if res.obj()["generated_shifts"] != float64(0) || shifts(patterned, inside) != 1 || shifts(patterned, `start_time > now() + interval '23 hours'`) != 0 {
		t.Fatalf("after the edit: %s, inside %d", res.raw, shifts(patterned, inside))
	}
	counts(atA, patterned, "after the template edit")

	// Giving the template to someone else rosters them from today as usual.
	cover := r.guard("DE cover", a)
	edit(cover, to)
	if shifts(cover, inside) != 1 || shifts(patterned, inside) != 1 {
		t.Fatalf("after the reassignment: cover %d, gone %d", shifts(cover, inside), shifts(patterned, inside))
	}
	setStatus(cover, "DE cover", "inactive")
	e.expect(r.do("DELETE", "/api/v1/shift-templates/"+tpl, r.admin, "", nil), 204, "delete template")
	if shifts(cover, inside) != 1 || shifts(cover, later) != 0 {
		t.Fatalf("after the delete: %d inside, %d later", shifts(cover, inside), shifts(cover, later))
	}
}
