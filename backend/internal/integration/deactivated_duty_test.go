//go:build integration

package integration

import (
	"context"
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

// TAQ-66 review: only the shift running or about to start when the guard is
// deactivated counts without a clock-in. Later ones, one-off or from a
// template, do not make a dismissed guard "on shift" again.
func TestDeactivationEndsTheSchedule(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	r := roster{e, e.web(realm2, "de-admin", "admin")}
	// No clock window, so that "later" can be seconds away.
	exact := e.expect(r.do("POST", "/api/v1/sites", r.admin, "", map[string]any{
		"name": "DE exact", "timezone": "Asia/Jakarta", "config_json": map[string]any{"clock_window_minutes": 0}}), 201, "site").str("id")
	wide := r.site("DE wide", "Asia/Jakarta") // the default 15 minutes
	atExact, atWide := r.tablet("de-tab-exact", exact), r.tablet("de-tab-wide", wide)
	setStatus := func(g, site, name, status string) {
		t.Helper()
		e.expect(r.do("PUT", "/api/v1/guards/"+g, r.admin, "", map[string]any{"name": name, "site_id": site, "status": status}), 200, status)
	}
	sos := func(tab, g string, body map[string]any) resp { return e.do("POST", "/api/v1/sos", tab, g, body) }
	now := time.Now().UTC().Truncate(time.Second)
	today := now.Format("2006-01-02")
	future := func(g string) int {
		return r.count(`SELECT count(*) FROM shifts WHERE guard_id = $1 AND start_time > now()`, g)
	}

	soon := r.guard("DE soon", wide)
	e.expect(r.shift(wide, soon, now.Add(10*time.Minute), now.Add(4*time.Hour)), 201, "starts in 10 minutes")
	setStatus(soon, wide, "DE soon", "inactive")
	e.expect(sos(atWide, soon, map[string]any{}), 201, "SOS for the shift about to start")

	past := r.guard("DE past", wide)
	e.expect(r.shift(wide, past, now.Add(-30*time.Hour), now.Add(-22*time.Hour)), 201, "yesterday, no clock-in")
	setStatus(past, wide, "DE past", "inactive")
	e.expect(sos(atWide, past, map[string]any{"fired_at": rfc(now.Add(-28 * time.Hour))}), 201, "queued SOS from before the deactivation")

	later := r.guard("DE later", exact)
	e.expect(r.template(exact, later, "08:00", "16:00", today, everyDay...), 201, "template")
	if future(later) == 0 {
		t.Fatal("no generated shifts to start with")
	}
	setStatus(later, exact, "DE later", "inactive")
	time.Sleep(2100 * time.Millisecond)
	start := time.Now().UTC().Truncate(time.Second)
	// Replace whatever is running today with a shift that starts after the deactivation.
	ownerExec(t, e.pool, `DELETE FROM shifts WHERE guard_id = '`+later+`' AND start_time < now() + interval '1 day'`)
	e.expect(r.shift(exact, later, start, start.Add(time.Hour)), 201, "a shift after the deactivation")
	refused := func(what string) {
		t.Helper()
		if res := e.expect(sos(atExact, later, map[string]any{}), 403, what); res.str("code") != "guard_not_allowed" {
			t.Fatalf("%s: %s", what, res.raw)
		}
		if r.rosterEntry(atExact, later) != nil {
			t.Fatalf("%s: on the roster", what)
		}
	}
	refused("shift after the deactivation")
	setStatus(later, exact, "DE later renamed", "inactive")
	refused("after editing the deactivated guard")

	// The generator makes nothing for a deactivated guard, and resumes on reactivation.
	ownerExec(t, e.pool, `DELETE FROM shifts WHERE guard_id = '`+later+`' AND start_time > now()`)
	if _, _, err := service.GenerateAllShifts(ctx, e.pool); err != nil {
		t.Fatal(err)
	}
	if n := future(later); n != 0 {
		t.Fatalf("%d shifts generated for a deactivated guard", n)
	}
	setStatus(later, exact, "DE later", "active")
	e.expect(sos(atExact, later, map[string]any{}), 201, "active again")
	if _, _, err := service.GenerateAllShifts(ctx, e.pool); err != nil {
		t.Fatal(err)
	}
	if future(later) == 0 {
		t.Fatal("no shifts after the reactivation")
	}
}
