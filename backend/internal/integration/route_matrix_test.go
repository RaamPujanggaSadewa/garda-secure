//go:build integration

package integration

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/securepatrol/backend/internal/config"
	"github.com/securepatrol/backend/internal/service"
)

// TAQ-25: every route is either proven to stay inside the caller's sites
// (scopedRoutes, listRoutes) or classified below as having nothing of another
// tenant to leak. A new route of handler.Mount fails TestRouteMatrix until it
// is put in one of them. /health, /ready and /metrics are mounted by main and
// carry no tenant data.

// unscopedRoutes names the routes that take no site or record ID of a tenant.
var unscopedRoutes = map[string][]string{
	// The caller's own identity, tablet, browsers or Keycloak realm.
	"own-data": {
		"GET /api/v1/me",
		"POST /api/v1/sites", // the caller's realm; a vendor admin: the named client's (vendor_staff_test.go)
		"POST /api/v1/device/register", "GET /api/v1/device/me", "GET /api/v1/device/roster",
		"GET /api/v1/device/routes", "GET /api/v1/device/shifts", "GET /api/v1/device/status",
		"GET /api/v1/device/sos", "POST /api/v1/device/telemetry",
		"PUT /api/v1/device/push-token", "DELETE /api/v1/device/push-token",
		// Tablet creates go to the tablet's site. Replaying another owner's record
		// ID is TestIdempotentReplayIsScopedToOwner.
		"POST /api/v1/attendance/clock-in", "POST /api/v1/incidents", "POST /api/v1/sos",
		"POST /api/v1/defects", "POST /api/v1/visitors", "POST /api/v1/media",
		"GET /api/v1/notifications/event-types", "GET /api/v1/notifications/channels",
		"GET /api/v1/push/config", "GET /api/v1/push/subscriptions", "POST /api/v1/push/subscriptions",
		"DELETE /api/v1/push/subscriptions/:id", "GET /api/v1/push/preferences",
		"PUT /api/v1/push/preferences", "POST /api/v1/push/test",
		"GET /api/v1/users", "POST /api/v1/users", "GET /api/v1/users/:id", "PUT /api/v1/users/:id",
		"POST /api/v1/users/:id/reset-password", "POST /api/v1/users/:id/reset-otp",
		"POST /api/v1/users/:id/logout", "GET /api/v1/device-accounts", "POST /api/v1/device-accounts",
		"PUT /api/v1/device-accounts/:id", "POST /api/v1/device-accounts/:id/reset-password",
	},
	// Unrestricted admin of the vendor realm only (clients_test.go).
	"vendor": {
		"GET /api/v1/clients", "GET /api/v1/clients/preview", "POST /api/v1/clients",
		"PUT /api/v1/clients/:id", "PUT /api/v1/sites/:id/client",
		"PATCH /api/v1/clients/:id/deactivate", "PATCH /api/v1/clients/:id/activate",
	},
	// Install-wide, platform-admin only.
	"platform": {
		"GET /api/v1/notifications/ops-event-types", "GET /api/v1/notifications/ops-rules",
		"POST /api/v1/notifications/ops-rules", "PUT /api/v1/notifications/ops-rules/:id",
		"DELETE /api/v1/notifications/ops-rules/:id", "GET /api/v1/notifications/ops-log",
		"POST /api/v1/notifications/ops-log/:id/retry",
		"GET /api/v1/settings/channels", "PUT /api/v1/settings/channels", "POST /api/v1/settings/channels/test",
		"GET /api/v1/backups", "POST /api/v1/backups",
		"GET /api/v1/system/status",
		// Web-triggered update API (TAQ-37 Part 2, D-118). Stricter still:
		// platform-admin + fresh OTP; carries no site/record id of a tenant.
		"POST /api/v1/system/update/plan", "POST /api/v1/system/update/apply",
		"GET /api/v1/system/update/stream",
	},
	// No tenant data without a ticket from the scoped POST /ws/ticket.
	"public": {"GET /api/v1/ws/patrol"},
}

type tenant struct {
	fieldSite
	mark string // in every name and text of this tenant's records

	device, shift, spareShift, template, attendance, route, session, scan string
	incident, sos, defect, visitor, floorplan, spareFloorplan, rule       string
	logRow, photo                                                         string
}

type matrixCall struct {
	route string // as in app.GetRoutes
	path  string // {x} is replaced by the tenant's ID x
	body  map[string]any
	// own is the status with the caller's own IDs (0 = 200).
	own int
	// limitedOwn replaces own for the site-limited caller.
	limitedOwn int
	// has is what the own response must contain: "" = the tenant's mark,
	// "-" = nothing (empty or binary answer), "{x}" = an ID.
	has string
	// tablet calls use the own site's tablet instead of a web admin.
	tablet bool
}

// scopedRoutes are called in this order, so destructive calls come last.
func scopedRoutes(today, from, to string) []matrixCall {
	month := today[:7]
	span := "from=" + from + "&to=" + to
	future := rfc(time.Now().Add(72 * time.Hour))
	futureEnd := rfc(time.Now().Add(80 * time.Hour))
	return []matrixCall{
		{route: "GET /api/v1/sites/:id", path: "/sites/{site}"},
		{route: "GET /api/v1/sites/:id/chain/verify", path: "/sites/{site}/chain/verify?" + span, has: "{site}"},
		{route: "GET /api/v1/sites/:id/chain/export", path: "/sites/{site}/chain/export?" + span, has: "{site}"},
		{route: "GET /api/v1/sites/:id/chain/exports", path: "/sites/{site}/chain/exports", has: "{site}"},
		{route: "GET /api/v1/sites/:id/proof-pack", path: "/sites/{site}/proof-pack?month=" + month, has: "-"},
		{route: "GET /api/v1/sites/:id/floorplans", path: "/sites/{site}/floorplans"},
		{route: "GET /api/v1/guards", path: "/guards?site_id={site}"},
		{route: "GET /api/v1/guards/:id", path: "/guards/{guard}"},
		{route: "GET /api/v1/shift-templates", path: "/shift-templates?site_id={site}", has: "{template}"},
		{route: "GET /api/v1/shifts", path: "/shifts?site_id={site}&" + span, has: "{shift}"},
		{route: "GET /api/v1/attendance/daily", path: "/attendance/daily?site_id={site}&date=" + today},
		{route: "GET /api/v1/attendance/review", path: "/attendance/review?site_id={site}"},
		{route: "GET /api/v1/attendance/shifts/:shiftId/history", path: "/attendance/shifts/{shift}/history", has: "-"},
		{route: "GET /api/v1/attendance/:id/history", path: "/attendance/{attendance}/history", has: "-"},
		{route: "GET /api/v1/attendance/:id/chain", path: "/attendance/{attendance}/chain", has: "{attendance}"},
		{route: "GET /api/v1/patrol/routes", path: "/patrol/routes?site_id={site}"},
		{route: "GET /api/v1/patrol/routes/:id", path: "/patrol/routes/{route}"},
		{route: "GET /api/v1/patrol/routes/:id/schedules", path: "/patrol/routes/{route}/schedules", has: "-"},
		{route: "GET /api/v1/patrol/live", path: "/patrol/live?site_id={site}"},
		{route: "GET /api/v1/patrol/sessions", path: "/patrol/sessions?site_id={site}&" + span},
		{route: "GET /api/v1/patrol/sessions/:id", path: "/patrol/sessions/{session}"},
		{route: "GET /api/v1/patrol/sessions/:id", path: "/patrol/sessions/{session}", tablet: true},
		{route: "GET /api/v1/patrol/scans/:id/chain", path: "/patrol/scans/{scan}/chain", has: "{scan}"},
		{route: "POST /api/v1/ws/ticket", path: "/ws/ticket", body: map[string]any{"site_id": "{site}"}, has: "-"},
		{route: "GET /api/v1/incidents", path: "/incidents?site_id={site}"},
		{route: "GET /api/v1/incidents/:id", path: "/incidents/{incident}"},
		{route: "GET /api/v1/incidents/:id/chain", path: "/incidents/{incident}/chain", has: "{incident}"},
		{route: "GET /api/v1/incidents/:id/pdf", path: "/incidents/{incident}/pdf", has: "-"},
		{route: "GET /api/v1/sos", path: "/sos?site_id={site}"},
		{route: "GET /api/v1/defects", path: "/defects?site_id={site}"},
		{route: "GET /api/v1/visitors", path: "/visitors?site_id={site}"},
		{route: "GET /api/v1/visitors/:id", path: "/visitors/{visitor}"},
		{route: "GET /api/v1/media/url", path: "/media/url?key={photo}", has: "{photo}"},
		{route: "GET /api/v1/reports/attendance/daily", path: "/reports/attendance/daily?site_id={site}&date=" + today},
		{route: "GET /api/v1/reports/attendance/monthly", path: "/reports/attendance/monthly?site_id={site}&month=" + month},
		{route: "GET /api/v1/reports/patrol/sessions", path: "/reports/patrol/sessions?site_id={site}&" + span},
		{route: "GET /api/v1/reports/incidents", path: "/reports/incidents?site_id={site}"},
		{route: "GET /api/v1/reports/guards/kpi", path: "/reports/guards/kpi?site_id={site}&" + span},
		{route: "GET /api/v1/reports/patrol-compliance", path: "/reports/patrol-compliance?site_id={site}&" + span, has: "-"},
		{route: "GET /api/v1/reports/scorecard", path: "/reports/scorecard?site_id={site}&month=" + month},
		// Targets cover every site of a client, so a site-limited admin may not set them.
		{route: "PUT /api/v1/reports/scorecard/targets", path: "/reports/scorecard/targets?site_id={site}", body: map[string]any{}, limitedOwn: 403, has: "-"},
		{route: "GET /api/v1/dashboard/summary", path: "/dashboard/summary?site_id={site}", has: "-"},
		{route: "GET /api/v1/notifications/rules", path: "/notifications/rules?site_id={site}"},
		{route: "GET /api/v1/notifications/log", path: "/notifications/log?site_id={site}", has: "{logRow}"},
		{route: "GET /api/v1/flags", path: "/flags?site_id={site}&" + span},

		// Tablet writes before the route is changed under the session.
		{route: "POST /api/v1/device/guard-sessions", path: "/device/guard-sessions", body: map[string]any{"guard_id": "{guard}", "pin": "4826"}, tablet: true, has: "{guard}"},
		{route: "POST /api/v1/patrol/sessions/:id/scans", path: "/patrol/sessions/{session}/scans", body: map[string]any{"qr_code": "{mark}-QR"}, tablet: true, own: 201, has: "{session}"},
		{route: "POST /api/v1/patrol/sessions/:id/end", path: "/patrol/sessions/{session}/end", tablet: true, has: "{session}"},
		{route: "POST /api/v1/attendance/clock-out", path: "/attendance/clock-out", body: map[string]any{"attendance_id": "{attendance}"}, tablet: true, has: "{attendance}"},
		{route: "POST /api/v1/patrol/sessions", path: "/patrol/sessions", body: map[string]any{"route_id": "{route}"}, tablet: true, own: 201, has: "{route}"},
		{route: "POST /api/v1/visitors/:id/exit", path: "/visitors/{visitor}/exit", tablet: true},

		{route: "PUT /api/v1/sites/:id", path: "/sites/{site}", body: map[string]any{"name": "{mark} site"}},
		{route: "POST /api/v1/sites/:id/floorplans", path: "/sites/{site}/floorplans", own: 201},
		{route: "POST /api/v1/guards", path: "/guards", body: map[string]any{"name": "{mark} G3", "site_id": "{site}"}, own: 201},
		{route: "PUT /api/v1/guards/:id", path: "/guards/{guard2}", body: map[string]any{"name": "{mark} G2", "site_id": "{site}"}},
		{route: "PUT /api/v1/guards/:id/sites", path: "/guards/{guard2}/sites", body: map[string]any{"site_ids": []string{}}, has: "{guard2}"},
		{route: "PUT /api/v1/guards/:id/pin", path: "/guards/{guard2}/pin", body: map[string]any{"pin": "5937"}, has: "-"},
		{route: "POST /api/v1/shift-templates", path: "/shift-templates", body: map[string]any{"site_id": "{site}", "guard_id": "{guard2}", "start_time": "01:00", "end_time": "02:00", "weekdays": []int{1}, "valid_from": today}, own: 201, has: "{guard2}"},
		{route: "PUT /api/v1/shift-templates/:id", path: "/shift-templates/{template}", body: map[string]any{"site_id": "{site}", "guard_id": "{guard}", "start_time": "03:00", "end_time": "04:00", "weekdays": []int{2}, "valid_from": today}, has: "{template}"},
		{route: "POST /api/v1/shifts", path: "/shifts", body: map[string]any{"site_id": "{site}", "guard_id": "{guard2}", "start_time": rfc(time.Now().Add(96 * time.Hour)), "end_time": rfc(time.Now().Add(97 * time.Hour))}, own: 201, has: "{guard2}"},
		{route: "PUT /api/v1/shifts/:id", path: "/shifts/{spareShift}", body: map[string]any{"site_id": "{site}", "guard_id": "{guard}", "start_time": future, "end_time": futureEnd}, has: "{spareShift}"},
		{route: "POST /api/v1/attendance/:id/review", path: "/attendance/{attendance}/review", body: map[string]any{"note": "ok"}, has: "{attendance}"},
		{route: "PUT /api/v1/attendance/shifts/:shiftId/override", path: "/attendance/shifts/{shift}/override", body: map[string]any{"status": "late", "reason": "matrix"}, has: "{shift}"},
		{route: "POST /api/v1/patrol/routes", path: "/patrol/routes", body: map[string]any{"site_id": "{site}", "name": "{mark} route 2", "checkpoints": []any{map[string]any{"name": "Back", "qr_code": "{mark}-QR2", "order_index": 0}}}, own: 201},
		{route: "PUT /api/v1/patrol/routes/:id", path: "/patrol/routes/{route}", body: map[string]any{"name": "{mark} route", "checkpoints": []any{map[string]any{"name": "Gate", "qr_code": "{mark}-QR", "order_index": 0}}}},
		{route: "POST /api/v1/patrol/routes/:id/regenerate-qr", path: "/patrol/routes/{route}/regenerate-qr"},
		{route: "PUT /api/v1/patrol/routes/:id/schedules", path: "/patrol/routes/{route}/schedules", body: map[string]any{"schedules": []any{}}, has: "-"},
		{route: "PUT /api/v1/incidents/:id/status", path: "/incidents/{incident}/status", body: map[string]any{"status": "in_progress"}},
		{route: "POST /api/v1/incidents/:id/amendments", path: "/incidents/{incident}/amendments", body: map[string]any{"changes": map[string]any{"location": "Dock"}, "reason": "matrix"}, own: 201, has: "{incident}"},
		{route: "PUT /api/v1/defects/:id/status", path: "/defects/{defect}/status", body: map[string]any{"status": "in_progress"}},
		{route: "POST /api/v1/flags/review", path: "/flags/review", body: map[string]any{"kind": "defect", "record_id": "{defect}", "flag": "guard_unverified"}},
		{route: "POST /api/v1/sos/:id/acknowledge", path: "/sos/{sos}/acknowledge"},
		{route: "POST /api/v1/notifications/rules", path: "/notifications/rules", body: map[string]any{"site_id": "{site}", "event_type": "sos", "channel": "email", "recipient": "{mark}-2@example.com"}, own: 201},
		{route: "PUT /api/v1/notifications/rules/:id", path: "/notifications/rules/{rule}", body: map[string]any{"enabled": false}},
		{route: "POST /api/v1/notifications/log/:id/retry", path: "/notifications/log/{logRow}/retry", has: "-"},

		{route: "DELETE /api/v1/shifts/:id", path: "/shifts/{spareShift}", own: 204, has: "-"},
		{route: "DELETE /api/v1/shift-templates/:id", path: "/shift-templates/{template}", own: 204, has: "-"},
		{route: "DELETE /api/v1/notifications/rules/:id", path: "/notifications/rules/{rule}", own: 204, has: "-"},
		{route: "DELETE /api/v1/sites/:id/floorplans/:floorplanId", path: "/sites/{site}/floorplans/{spareFloorplan}", own: 204, has: "-"},
		// An active tablet and future shifts block deactivation (D-060).
		{route: "PATCH /api/v1/sites/:id/deactivate", path: "/sites/{site}/deactivate", own: 409, has: "-"},
		{route: "PATCH /api/v1/sites/:id/activate", path: "/sites/{site}/activate"},
		{route: "PUT /api/v1/devices/:id", path: "/devices/{device}", body: map[string]any{"status": "active", "site_id": "{site}"}},
		{route: "POST /api/v1/devices/:id/reset", path: "/devices/{device}/reset"},
	}
}

// listRoutes answer without an ID: the own mark is there, a foreign one is not.
var listRoutes = []struct {
	route, path string
	// realmWide lists have no site filter for a caller without a sites claim,
	// and none at all for a limited one.
	realmWide bool
	// hide is what another realm's rows hold, when not its mark or site ID:
	// the caller's own refused requests are in the audit log with both.
	hide string
}{
	{route: "GET /api/v1/sites", path: "/sites"},
	{route: "GET /api/v1/guards", path: "/guards"},
	{route: "GET /api/v1/devices", path: "/devices"},
	{route: "GET /api/v1/sos/active", path: "/sos/active"},
	{route: "GET /api/v1/flags", path: "/flags?{span}&limit=200"},
	{route: "GET /api/v1/notifications/log", path: "/notifications/log?limit=1000"},
	{route: "GET /api/v1/audit", path: "/audit?resource_type=sites&limit=500", realmWide: true, hide: "mx-admin-b"},
}

func (tn *tenant) fill(s string) string {
	return strings.NewReplacer(
		"{mark}", tn.mark, "{site}", tn.site, "{guard}", tn.guard, "{guard2}", tn.guard2, "{device}", tn.device,
		"{shift}", tn.shift, "{spareShift}", tn.spareShift, "{template}", tn.template, "{attendance}", tn.attendance,
		"{route}", tn.route, "{session}", tn.session, "{scan}", tn.scan, "{incident}", tn.incident, "{sos}", tn.sos,
		"{defect}", tn.defect, "{visitor}", tn.visitor, "{floorplan}", tn.floorplan, "{spareFloorplan}", tn.spareFloorplan, "{rule}", tn.rule,
		"{logRow}", tn.logRow, "{photo}", tn.photo,
	).Replace(s)
}

func (tn *tenant) fillAny(v any) any {
	switch x := v.(type) {
	case string:
		return tn.fill(x)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = tn.fillAny(e)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			out[k] = tn.fillAny(e)
		}
		return out
	}
	return v
}

func (e *env) uploadPlan(token, site, name string) resp {
	e.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("name", name)
	fw, _ := mw.CreateFormFile("file", "plan.jpg")
	_, _ = fw.Write(jpegWithGPS(e.t, 90))
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/api/v1/sites/"+site+"/floorplans", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := e.app.Test(req, 30_000)
	if err != nil {
		e.t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	r := resp{status: res.StatusCode, raw: raw}
	_ = json.Unmarshal(raw, &r.body)
	return r
}

// newTenant creates one site with a record behind every scoped route.
func (e *env) newTenant(realm, admin, mark string) *tenant {
	e.t.Helper()
	ctx := context.Background()
	tn := &tenant{mark: mark, fieldSite: e.newFieldSite(realm, admin, mark)}
	post := func(path, token, guard string, body map[string]any) string {
		e.t.Helper()
		r := e.do("POST", "/api/v1"+path, token, guard, body)
		if r.status/100 != 2 || r.str("id") == "" {
			e.t.Fatalf("seed %s %s: %d %s", mark, path, r.status, r.raw)
		}
		return r.str("id")
	}
	one := func(sql string, args ...any) string {
		e.t.Helper()
		var s string
		if err := e.pool.QueryRow(ctx, sql, args...).Scan(&s); err != nil {
			e.t.Fatalf("seed %s: %s: %v", mark, sql, err)
		}
		return s
	}
	tn.device = one(`SELECT id::text FROM devices WHERE site_id = $1`, tn.site)
	for _, ev := range []string{"incident_filed", "sos"} {
		tn.rule = post("/notifications/rules", admin, "", map[string]any{
			"site_id": tn.site, "event_type": ev, "channel": "email", "recipient": mark + "@example.com"})
	}
	now := time.Now().UTC()
	shift := func(guard string, start, end time.Time) string {
		return post("/shifts", admin, "", map[string]any{
			"site_id": tn.site, "guard_id": guard, "start_time": rfc(start), "end_time": rfc(end)})
	}
	tn.shift = shift(tn.guard, now.Add(-time.Minute), now.Add(8*time.Hour))
	tn.spareShift = shift(tn.guard, now.Add(48*time.Hour), now.Add(56*time.Hour))
	tpl := e.expect(e.do("POST", "/api/v1/shift-templates", admin, "", map[string]any{
		"site_id": tn.site, "guard_id": tn.guard, "start_time": "08:00", "end_time": "16:00",
		"weekdays": []int{1}, "valid_from": now.Format("2006-01-02")}), 201, "template")
	tn.template = one(`SELECT id::text FROM shift_templates WHERE id = $1`, tpl.obj()["template"].(map[string]any)["id"])
	tn.attendance = post("/attendance/clock-in", tn.tablet, tn.guard, map[string]any{})
	if _, err := e.pool.Exec(ctx, `UPDATE attendance_records SET needs_review = true WHERE id = $1`, tn.attendance); err != nil {
		e.t.Fatal(err)
	}
	fp := e.expect(e.uploadPlan(admin, tn.site, mark+" plan"), 201, "floor plan")
	tn.floorplan = fp.str("id")
	tn.spareFloorplan = e.expect(e.uploadPlan(admin, tn.site, mark+" spare plan"), 201, "spare floor plan").str("id")
	tn.route = post("/patrol/routes", admin, "", map[string]any{
		"site_id": tn.site, "name": mark + " route",
		"checkpoints": []map[string]any{{"name": "Gate", "qr_code": mark + "-QR", "order_index": 0}}})
	tn.session = post("/patrol/sessions", tn.tablet, tn.guard, map[string]any{"route_id": tn.route})
	tn.scan = post("/patrol/sessions/"+tn.session+"/scans", tn.tablet, tn.guard, map[string]any{"qr_code": mark + "-QR"})
	tn.photo = service.ObjectKey(tn.site, "incident", uuid.NewString(), "jpg")
	tn.incident = post("/incidents", tn.tablet, tn.guard, map[string]any{
		"type": "theft", "description": mark + " incident", "photo_object_keys": []string{tn.photo}})
	tn.sos = post("/sos", tn.tablet, tn.guard, map[string]any{})
	// Without a guard token the record is flagged guard_unverified.
	d := e.doH("POST", "/api/v1/defects", tn.tablet, tn.guard,
		map[string]any{"defect_type": "CCTV", "description": mark + " defect"}, map[string]string{"X-Guard-Token": ""})
	tn.defect = e.expect(d, 201, "defect").str("id")
	tn.visitor = post("/visitors", tn.tablet, tn.guard, map[string]any{"visitor_name": mark + " visitor"})
	tn.logRow = one(`UPDATE notification_log SET status = 'failed' WHERE id =
		(SELECT id FROM notification_log WHERE site_id = $1 AND channel = 'email' ORDER BY created_at LIMIT 1)
		RETURNING id::text`, tn.site)
	return tn
}

// bodyHas also looks inside a zip answer.
func bodyHas(raw []byte, want string) bool {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return bytes.Contains(raw, []byte(want))
	}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			return false
		}
		data, _ := io.ReadAll(rc)
		_ = rc.Close()
		if bytes.Contains(data, []byte(want)) {
			return true
		}
	}
	return false
}

func TestRouteMatrix(t *testing.T) {
	s3 := &fakeS3{objs: map[string]fakeObj{}}
	srv := httptest.NewServer(s3)
	defer srv.Close()
	e := newEnv(t, func(c *config.Config) { c.MinioEndpoint = strings.TrimPrefix(srv.URL, "http://") })

	adminA := e.web(realm3, "mx-admin-a", "admin")
	adminB := e.web(realm4, "mx-admin-b", "admin")
	// Days are the sites' days (their default zone), not UTC ones. Each tenant's
	// shift starts a minute ago and `today` has to be its day.
	zone, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(-time.Minute).In(zone)
	today := now.Format("2006-01-02")
	from := now.AddDate(0, 0, -2).Format("2006-01-02")
	to := now.AddDate(0, 0, 5).Format("2006-01-02")
	calls := scopedRoutes(today, from, to)

	t.Run("every route is classified", func(t *testing.T) {
		known := map[string]bool{}
		for _, rs := range unscopedRoutes {
			for _, r := range rs {
				known[r] = true
			}
		}
		for _, c := range calls {
			known[c.route] = true
		}
		for _, l := range listRoutes {
			known[l.route] = true
		}
		served := map[string]bool{}
		for _, r := range e.app.GetRoutes(true) {
			if r.Method == "HEAD" {
				continue
			}
			name := r.Method + " " + strings.TrimSuffix(r.Path, "/")
			served[name] = true
			if !known[name] {
				t.Errorf("route %q is not classified: add it to scopedRoutes, listRoutes or unscopedRoutes", name)
			}
		}
		for name := range known {
			if !served[name] {
				t.Errorf("%q is classified but not served", name)
			}
		}
	})

	for _, caller := range []string{"whole realm", "site limited"} {
		t.Run(caller, func(t *testing.T) {
			e.t = t
			suffix := strings.ReplaceAll(caller, " ", "-")
			own := e.newTenant(realm3, adminA, "mx-own-"+suffix)
			sibling := e.newTenant(realm3, adminA, "mx-sib-"+suffix)
			other := e.newTenant(realm4, adminB, "mx-oth-"+suffix)
			token := e.web(realm3, "mx-"+suffix, "admin")
			foreign := []*tenant{other}
			if caller == "site limited" {
				token = e.webSites(realm3, "mx-"+suffix, []string{own.site}, "admin")
				foreign = append(foreign, sibling)
			}
			send := func(c matrixCall, ids *tenant) resp {
				e.t = t
				method, _, _ := strings.Cut(c.route, " ")
				tok, guard := token, ""
				if c.tablet {
					tok, guard = own.tablet, own.guard
				}
				if c.route == "POST /api/v1/sites/:id/floorplans" {
					return e.uploadPlan(tok, ids.site, ids.mark+" plan 2")
				}
				// With an ID in the path, the body names own records: a
				// refused body must not hide a missing check on the path.
				bodyIDs := ids
				if strings.Contains(c.path, "{") && !strings.Contains(c.path, "?") {
					bodyIDs = own
				}
				var body any
				if c.body != nil {
					body = bodyIDs.fillAny(c.body)
				}
				return e.do(method, "/api/v1"+ids.fill(c.path), tok, guard, body)
			}

			// Foreign IDs first: a hole must not be hidden by an own call
			// that deleted the record. A tablet is bound to one site, so the
			// sibling is foreign to it for either caller.
			for _, c := range calls {
				targets := foreign
				if c.tablet {
					targets = []*tenant{other, sibling}
				}
				for _, f := range targets {
					r := send(c, f)
					if r.status != 404 && r.status != 403 {
						t.Errorf("%s with %s IDs: %d %.200s, want 404 or 403", c.route, f.mark, r.status, r.raw)
					}
				}
			}

			for _, l := range listRoutes {
				path := strings.ReplaceAll(l.path, "{span}", "from="+from+"&to="+to)
				r := e.do("GET", "/api/v1"+path, token, "", nil)
				if l.realmWide && caller == "site limited" {
					if r.status != 403 {
						t.Errorf("%s: %d, want 403", l.route, r.status)
					}
					continue
				}
				if r.status != 200 || !bodyHas(r.raw, own.mark) && !bodyHas(r.raw, own.site) {
					t.Errorf("%s: %d %.300s, want 200 with %s", l.route, r.status, r.raw, own.mark)
				}
				hidden := foreign
				if l.realmWide {
					hidden = []*tenant{other}
				}
				for _, f := range hidden {
					unwanted := []string{f.mark, f.site}
					if l.hide != "" {
						unwanted = []string{l.hide}
					}
					for _, s := range unwanted {
						if bodyHas(r.raw, s) {
							t.Errorf("%s shows records of %s (%s)", l.route, f.mark, s)
						}
					}
				}
			}

			// A tablet waiting for a site is listed in its own realm only, also
			// for a limited admin, who has to be able to approve it.
			for realm, name := range map[string]string{realm3: "mx-free-own-" + suffix, realm4: "mx-free-oth-" + suffix} {
				tablet := e.token(realm, "tablet-"+uuid.NewString(), "securepatrol-tablet", "device")
				e.expect(e.do("POST", "/api/v1/device/register", tablet, "", map[string]any{"name": name}), 200, "register "+name)
			}
			devices := e.expect(e.do("GET", "/api/v1/devices", token, "", nil), 200, "devices").raw
			if !bodyHas(devices, "mx-free-own-"+suffix) || bodyHas(devices, "mx-free-oth-"+suffix) {
				t.Errorf("GET /devices: want the own realm's unassigned tablet and not the other's: %.400s", devices)
			}

			// A tablet acts only for guards of its site.
			for _, f := range []*tenant{other, sibling} {
				r := e.do("POST", "/api/v1/defects", own.tablet, f.guard, map[string]any{"defect_type": "CCTV"})
				if r.status != 403 {
					t.Errorf("defect filed as the guard of %s: %d %.200s, want 403", f.mark, r.status, r.raw)
				}
			}

			// IDs inside an own request must not reach another tenant. Each is
			// first sent with own IDs, so a refusal is about the foreign one.
			inOwnRequest := func(name string, f *tenant) matrixCall {
				switch name {
				case "shift for a guard":
					return matrixCall{route: "POST /api/v1/shifts", path: "/shifts", body: map[string]any{"site_id": own.site, "guard_id": f.guard2, "start_time": rfc(time.Now().Add(120 * time.Hour)), "end_time": rfc(time.Now().Add(121 * time.Hour))}}
				case "route on a floor plan":
					return matrixCall{route: "POST /api/v1/patrol/routes", path: "/patrol/routes", body: map[string]any{"site_id": own.site, "name": own.mark + " planned", "checkpoints": []any{map[string]any{"name": "Gate", "order_index": 0, "floorplan_id": f.floorplan, "plan_x": 0.5, "plan_y": 0.5}}}}
				case "tablet to a site":
					return matrixCall{route: "PUT /api/v1/devices/:id", path: "/devices/" + own.device, body: map[string]any{"status": "active", "site_id": f.site}}
				case "guard placed at a site":
					return matrixCall{route: "PUT /api/v1/guards/:id/sites", path: "/guards/" + own.guard2 + "/sites", body: map[string]any{"site_ids": []string{f.site}}}
				case "guard moved to a site":
					return matrixCall{route: "PUT /api/v1/guards/:id", path: "/guards/" + own.guard, body: map[string]any{"name": own.mark + " G1", "site_id": f.site}}
				}
				t.Fatalf("unknown case %q", name)
				return matrixCall{}
			}
			for _, name := range []string{"shift for a guard", "route on a floor plan", "tablet to a site", "guard placed at a site", "guard moved to a site"} {
				if r := send(inOwnRequest(name, own), own); r.status/100 != 2 {
					t.Errorf("%s with own IDs: %d %.200s, want 2xx", name, r.status, r.raw)
				}
				for _, f := range foreign {
					if r := send(inOwnRequest(name, f), own); r.status/100 != 4 {
						t.Errorf("%s of %s: %d %.200s, want a 4xx refusal", name, f.mark, r.status, r.raw)
					}
				}
			}
			for _, f := range foreign {
				c := matrixCall{route: "DELETE /api/v1/sites/:id/floorplans/:floorplanId", path: "/sites/" + own.site + "/floorplans/" + f.floorplan}
				if r := send(c, own); r.status != 404 {
					t.Errorf("floor plan of %s under the own site: %d %.200s, want 404", f.mark, r.status, r.raw)
				}
			}

			for _, c := range calls {
				r := send(c, own)
				want := c.own
				if caller == "site limited" && c.limitedOwn != 0 {
					want = c.limitedOwn
				}
				if want == 0 {
					want = 200
				}
				if r.status != want {
					t.Errorf("%s own: %d %.300s, want %d", c.route, r.status, r.raw, want)
					continue
				}
				has := c.has
				if has == "" {
					has = "{mark}"
				}
				if has != "-" && !bodyHas(r.raw, own.fill(has)) {
					t.Errorf("%s own: answer has no %s: %.300s", c.route, has, r.raw)
				}
				for _, f := range foreign {
					if slices.Contains([]int{200, 201}, want) && bodyHas(r.raw, f.mark) {
						t.Errorf("%s own: answer shows records of %s", c.route, f.mark)
					}
				}
			}
		})
	}
}
