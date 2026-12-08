//go:build integration

package integration

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/securepatrol/backend/internal/config"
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
