//go:build integration

package integration

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/securepatrol/backend/internal/service"
)

// TAQ-28: the scorecard adds up the sites of one client that the caller may see,
// targets belong to that client, and the monthly e-mail holds only its own site.
func TestScorecard(t *testing.T) {
	w := newWorld(clientsEnv(t))
	ctx := context.Background()
	wib := mustLoc(t, "Asia/Jakarta")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := w.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	guards := map[string]string{}
	guard := func(site string) string {
		t.Helper()
		if guards[site] == "" {
			admin := w.admin
			if site == w.d1 {
				admin = w.dedAdmin
			}
			guards[site] = w.expect(w.do("POST", "/api/v1/guards", admin, "", map[string]any{
				"name": "Scorecard Budi " + site[:8], "site_id": site, "employee_id": "SC-" + site[:8]}), 201, "guard").str("id")
		}
		return guards[site]
	}
	day := 0
	shifts := func(site string, month time.Month, statuses ...string) {
		t.Helper()
		for _, status := range statuses {
			day++
			start := time.Date(2026, month, day, 8, 0, 0, 0, wib)
			var id string
			if err := w.pool.QueryRow(ctx, `INSERT INTO shifts (guard_id, site_id, start_time, end_time) VALUES ($1, $2, $3, $4) RETURNING id`,
				guard(site), site, start, start.Add(8*time.Hour)).Scan(&id); err != nil {
				t.Fatal(err)
			}
			exec(`INSERT INTO attendance_records (shift_id, guard_id, site_id, status) VALUES ($1, $2, $3, $4)`, id, guard(site), site, status)
		}
	}
	shifts(w.a1, 8, "present", "present", "present", "absent")
	shifts(w.a1, 7, "present")
	shifts(w.a2, 8, "late")
	shifts(w.b1, 8, "absent")
	// 00:30 WIB on 1 August is still July in UTC; it was answered after 6 minutes.
	received := time.Date(2026, 8, 1, 0, 30, 0, 0, wib)
	exec(`INSERT INTO sos_alerts (guard_id, site_id, fired_at, received_at, acknowledged_at, acknowledged_by) VALUES ($1, $2, $3, $3, $4, 'x')`,
		guard(w.a1), w.a1, received, received.Add(6*time.Minute))

	get := func(token, site string) map[string]any {
		t.Helper()
		return w.expect(w.do("GET", "/api/v1/reports/scorecard?month=2026-08&site_id="+site, token, "", nil), 200, "scorecard").obj()
	}
	num := func(card map[string]any, path ...string) any {
		t.Helper()
		var v any = card
		for _, p := range path {
			v = v.(map[string]any)[p]
		}
		return v
	}
	siteIDs := func(card map[string]any) []string {
		out := []string{}
		for _, s := range card["sites"].([]any) {
			out = append(out, s.(map[string]any)["site_id"].(string))
		}
		return out
	}
	want := func(what string, got, wanted any) {
		t.Helper()
		if got != wanted {
			t.Errorf("%s = %v, want %v", what, got, wanted)
		}
	}

	card := get(w.admin, w.a1)
	if got := siteIDs(card); !sameSet(got, w.a1, w.a2) {
		t.Errorf("client A scorecard has sites %v", got)
	}
	want("client", num(card, "client", "id"), w.a)
	want("previous month", card["previous_month"], "2026-07")
	want("attendance", num(card, "total", "current", "attendance_pct"), 80.0)
	want("on time", num(card, "total", "current", "on_time_pct"), 75.0)
	want("previous attendance", num(card, "total", "previous", "attendance_pct"), 100.0)
	want("sos response", num(card, "total", "current", "sos_response_minutes"), 6.0)
	want("no patrols", num(card, "total", "current", "patrol_completion_pct"), nil)
	want("target unset", num(card, "targets", "attendance_pct"), nil)
	want("may edit", card["can_edit_targets"], true)
	raw := w.do("GET", "/api/v1/reports/scorecard?month=2026-08&site_id="+w.a1, w.admin, "", nil).raw
	if strings.Contains(string(raw), "Scorecard Budi") || strings.Contains(string(raw), "SC-") {
		t.Errorf("the scorecard names guards: %s", raw)
	}

	// A limited user adds up only their sites; a client user their client's.
	limited := w.webSites(realmV, "sc-limited-"+w.run, []string{w.a1}, "admin")
	card = get(limited, w.a1)
	want("limited sites", slices.Equal(siteIDs(card), []string{w.a1}), true)
	want("limited attendance", num(card, "total", "current", "attendance_pct"), 75.0)
	want("limited may not edit", card["can_edit_targets"], false)
	client := w.claims(realmV, "sc-client-"+w.run, bound([]string{w.a}, []string{"by-client"}), "client-readonly")
	card = get(client, w.a2)
	want("client user sites", sameSet(siteIDs(card), w.a1, w.a2), true)
	w.expect(w.do("GET", "/api/v1/reports/scorecard?month=2026-08&site_id="+w.b1, client, "", nil), 404, "another client")

	// Targets belong to the client.
	put := func(token, site string, body map[string]any) resp {
		return w.do("PUT", "/api/v1/reports/scorecard/targets?site_id="+site, token, "", body)
	}
	w.expect(put(client, w.a1, map[string]any{"attendance_pct": 1}), 403, "client sets targets")
	w.wantCode(put(limited, w.a1, map[string]any{"attendance_pct": 1}), 403, "targets_need_all_sites", "limited admin")
	w.expect(put(w.web(realmV, "sc-sup-"+w.run, "supervisor"), w.a1, map[string]any{}), 403, "supervisor sets targets")
	w.wantCode(put(w.admin, w.a1, map[string]any{"attendance_pct": 101}), 400, "target_out_of_range", "101 %")
	w.wantCode(put(w.admin, w.a1, map[string]any{"sos_response_minutes": 0}), 400, "target_out_of_range", "0 min")
	w.expect(put(w.admin, w.a1, map[string]any{"attendance_pct": 90, "sos_response_minutes": 5}), 200, "set targets")
	want("a2 shares the target", num(get(w.admin, w.a2), "targets", "attendance_pct"), 90.0)
	want("b1 does not", num(get(w.admin, w.b1), "targets", "attendance_pct"), nil)
	want("free does not", num(get(w.admin, w.free), "targets", "attendance_pct"), nil)
	// Sites without a client share the realm's targets, in that realm only.
	w.expect(put(w.admin, w.free, map[string]any{"attendance_pct": 70}), 200, "realm targets")
	t.Cleanup(func() { ownerExec(t, w.pool, `DELETE FROM sla_targets`) })
	want("client A keeps its own", num(get(w.admin, w.a1), "targets", "attendance_pct"), 90.0)
	w.expect(put(w.dedAdmin, w.d1, map[string]any{"attendance_pct": 60}), 200, "dedicated realm")
	want("dedicated", num(get(w.dedAdmin, w.d1), "targets", "attendance_pct"), 60.0)
	want("a replaced set clears the rest", num(get(w.dedAdmin, w.d1), "targets", "sos_response_minutes"), nil)
	w.expect(w.do("GET", "/api/v1/reports/scorecard?site_id="+w.a1, w.dedAdmin, "", nil), 404, "another realm")
	w.expect(put(w.dedAdmin, w.a1, map[string]any{}), 404, "another realm's targets")

	// The monthly e-mail: each site's recipients get that site's scorecard.
	for _, r := range [][2]string{{w.a1, "sc-a1@example.com"}, {w.b1, "sc-b1@example.com"}} {
		w.expect(w.do("POST", "/api/v1/notifications/rules", w.admin, "", map[string]any{
			"site_id": r[0], "event_type": "monthly_recap", "channel": "email", "recipient": r[1]}), 201, "rule")
	}
	w.expect(w.do("POST", "/api/v1/notifications/rules", w.admin, "", map[string]any{
		"site_id": w.a1, "event_type": "monthly_recap", "channel": "whatsapp", "recipient": "081200002801"}), 201, "whatsapp rule")
	orig := service.Now
	service.Now = func() time.Time { return time.Date(2026, 9, 1, 8, 0, 0, 0, wib) }
	defer func() { service.Now = orig }()
	if err := w.sched.MonthlyRecap(ctx); err != nil {
		t.Fatal(err)
	}
	mail := func(recipient string) string {
		t.Helper()
		var body string
		if err := w.pool.QueryRow(ctx, `SELECT body FROM notification_log WHERE recipient = $1 AND event_type = 'monthly_recap'`,
			recipient).Scan(&body); err != nil {
			t.Fatalf("%s: %v", recipient, err)
		}
		return body
	}
	a1 := mail("sc-a1@example.com")
	// a1 alone is 75 % (3 of 4), not the client's 80 %.
	for _, s := range []string{"<h2>Rapor layanan", "<td>Kehadiran</td><td>75,0%</td><td>100,0%</td><td>-25,0</td><td>≥ 90,0% (belum tercapai)</td>"} {
		if !strings.Contains(a1, s) {
			t.Errorf("a1 e-mail lacks %q:\n%s", s, a1)
		}
	}
	// WhatsApp cuts long messages: the scorecard follows the recap, never pushes it out.
	if wa := mail("6281200002801"); !strings.HasPrefix(wa, "Rekap absensi") || !strings.Contains(wa, "Rapor layanan") {
		t.Errorf("whatsapp: %s", wa)
	}
	b1 := mail("sc-b1@example.com")
	if !strings.Contains(b1, "<td>Kehadiran</td><td>0,0%</td>") || strings.Contains(b1, "90,0%") || strings.Contains(b1, "a1 "+w.run) {
		t.Errorf("b1 e-mail: %s", b1)
	}
	if n := w.count(`SELECT COUNT(*) FROM notification_log WHERE recipient LIKE 'sc-%@example.com' AND event_type = 'monthly_recap'`); n != 2 {
		t.Errorf("recap deliveries = %d, want one per site's own rule", n)
	}
}
