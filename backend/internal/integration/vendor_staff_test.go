//go:build integration

package integration

import (
	"context"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/securepatrol/backend/internal/config"
)

// Vendor staff across realms (TAQ-25 design PR 4): admin, supervisor and hr of
// the vendor realm see every client, narrowed per person by "sites".

// Every route works for a vendor admin on a site of another realm, a limited one
// stays inside the listed sites, and the other realm's admin gains nothing.
func TestRouteMatrixAsVendorStaff(t *testing.T) {
	s3 := &fakeS3{objs: map[string]fakeObj{}}
	srv := httptest.NewServer(s3)
	defer srv.Close()
	// realm3 is the vendor, realm4 a realm that is not.
	e := clientsEnv(t, func(c *config.Config) {
		c.MinioEndpoint = strings.TrimPrefix(srv.URL, "http://")
		c.VendorRealm = realm3
	})
	zone, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(-time.Minute).In(zone)
	today, from, to := now.Format("2006-01-02"), now.AddDate(0, 0, -2).Format("2006-01-02"), now.AddDate(0, 0, 5).Format("2006-01-02")
	adminV, adminO := e.web(realm3, "vs-admin-v", "admin"), e.web(realm4, "vs-admin-o", "admin")
	calls := scopedRoutes(today, from, to)

	for _, caller := range []string{"unrestricted", "limited"} {
		t.Run(caller, func(t *testing.T) {
			e.t = t
			own := e.newTenant(realm4, adminO, "vs-own-"+caller) // not the caller's realm
			home := e.newTenant(realm3, adminV, "vs-home-"+caller)
			t.Cleanup(func() {
				if _, err := e.pool.Exec(context.Background(), `DELETE FROM notification_log WHERE status = 'queued' AND site_id = ANY($1)`,
					[]string{own.site, home.site}); err != nil {
					t.Error(err)
				}
			})
			token := e.web(realm3, "vs-"+caller, "admin")
			if caller == "limited" {
				token = e.webSites(realm3, "vs-"+caller, []string{own.site}, "admin")
			}
			send := func(c matrixCall, tok string, ids *tenant) resp {
				e.t = t
				method, _, _ := strings.Cut(c.route, " ")
				if c.route == "POST /api/v1/sites/:id/floorplans" {
					return e.uploadPlan(tok, ids.site, ids.mark+" plan 2")
				}
				bodyIDs := ids
				if strings.Contains(c.path, "{") && !strings.Contains(c.path, "?") {
					bodyIDs = own
				}
				var body any
				if c.body != nil {
					body = bodyIDs.fillAny(c.body)
				}
				return e.do(method, "/api/v1"+ids.fill(c.path), tok, "", body)
			}
			for _, c := range calls {
				if c.tablet {
					continue
				}
				// The other realm's own admin never reaches the vendor's site.
				if r := send(c, adminO, home); r.status != 404 && r.status != 403 {
					t.Errorf("%s by the other realm's admin: %d %.200s, want 404 or 403", c.route, r.status, r.raw)
				}
				if caller == "limited" {
					if r := send(c, token, home); r.status != 404 && r.status != 403 {
						t.Errorf("%s with an unlisted site: %d %.200s, want 404 or 403", c.route, r.status, r.raw)
					}
				}
			}
			for _, l := range listRoutes {
				path := strings.ReplaceAll(l.path, "{span}", "from="+from+"&to="+to)
				r := e.do("GET", "/api/v1"+path, token, "", nil)
				if l.realmWide && caller == "limited" {
					e.expect(r, 403, l.route)
					continue
				}
				if r.status != 200 || !bodyHas(r.raw, own.mark) && !bodyHas(r.raw, own.site) {
					t.Errorf("%s: %d %.300s, want 200 with the other realm's records", l.route, r.status, r.raw)
				}
				if caller == "limited" && (bodyHas(r.raw, home.mark) || bodyHas(r.raw, home.site)) {
					t.Errorf("%s shows an unlisted site", l.route)
				}
			}
			for _, c := range calls {
				if c.tablet {
					continue
				}
				r := send(c, token, own)
				want, has := c.own, c.has
				if want == 0 {
					want = 200
				}
				if caller == "limited" && c.limitedOwn != 0 {
					want = c.limitedOwn
				}
				if has == "" {
					has = "{mark}"
				}
				if r.status != want || has != "-" && r.status/100 == 2 && !bodyHas(r.raw, own.fill(has)) {
					t.Errorf("%s across realms: %d %.300s, want %d with %s", c.route, r.status, r.raw, want, has)
				}
			}
		})
	}
}

// register is a new tablet of a realm waiting for approval.
func (e *env) register(realm, name string) string {
	e.t.Helper()
	tablet := e.token(realm, "tablet-"+uuid.NewString(), "securepatrol-tablet", "device")
	return e.expect(e.do("POST", "/api/v1/device/register", tablet, "", map[string]any{"name": name}), 200, "register "+name).str("id")
}

func (e *env) approve(admin, device, site, status string) resp {
	e.t.Helper()
	return e.do("PUT", "/api/v1/devices/"+device, admin, "", map[string]any{"status": status, "site_id": site})
}

// I3: a tablet downloads its site's roster and PIN hashes, so it is only ever
// put on a site of its own realm.
func TestATabletStaysInItsRealm(t *testing.T) {
	w := newWorld(clientsEnv(t))
	vendorTablet, dedTablet := w.register(realmV, "v "+w.run), w.register(realmD, "d "+w.run)
	w.wantCode(w.approve(w.admin, vendorTablet, w.d1, "active"), 409, "device_realm_mismatch", "a vendor tablet on a dedicated site")
	w.wantCode(w.approve(w.admin, vendorTablet, w.d1, "pending"), 409, "device_realm_mismatch", "assigned without approving")
	w.wantCode(w.approve(w.admin, dedTablet, w.a1, "active"), 409, "device_realm_mismatch", "a dedicated tablet on a vendor site")
	w.expect(w.approve(w.admin, dedTablet, w.d1, "active"), 200, "approved by the vendor on a site of its realm")
	// Revoking must not write another realm's site either: a reset would keep it.
	w.wantCode(w.approve(w.admin, dedTablet, w.a1, "revoked"), 409, "device_realm_mismatch", "revoked onto a vendor site")
	w.expect(w.approve(w.admin, dedTablet, w.d1, "revoked"), 200, "revoked where it is")

	// A tablet waiting for a site, of another realm, is for unrestricted vendor
	// admins only.
	waiting := w.register(realmD, "waiting "+w.run)
	limited := w.webSites(realmV, "lim-"+w.run, []string{w.d1}, "admin")
	all := w.expect(w.do("GET", "/api/v1/devices", w.admin, "", nil), 200, "devices").raw
	some := w.expect(w.do("GET", "/api/v1/devices", limited, "", nil), 200, "devices").raw
	if !bodyHas(all, waiting) {
		t.Error("the vendor admin does not see the other realm's waiting tablet")
	}
	if bodyHas(some, waiting) || !bodyHas(some, dedTablet) || bodyHas(some, vendorTablet+`","site_id`) {
		t.Errorf("a limited vendor admin sees %.600s", some)
	}
	w.expect(w.approve(limited, waiting, w.d1, "active"), 404, "limited admin approving it")
}

func TestVendorAdminCreatesSitesAndGuardsInAClientsRealm(t *testing.T) {
	w := newWorld(clientsEnv(t))
	e := w.env
	site := e.newSite(w.admin, map[string]any{"name": "new d " + w.run, "client_org_id": w.d})
	if site.str("keycloak_realm") != realmD || site.str("client_org_id") != w.d {
		t.Fatalf("site of a client with its own realm = %s", site.raw)
	}
	e.expect(e.do("GET", "/api/v1/sites/"+site.str("id"), w.dedAdmin, "", nil), 200, "its admin")
	ownerExec(t, e.pool, `UPDATE client_orgs SET active = false WHERE id = '`+w.d+`'`)
	e.wantCode(e.do("POST", "/api/v1/sites", w.admin, "", map[string]any{"name": "x", "client_org_id": w.d}),
		409, "client_inactive", "a site of an inactive client")
	ownerExec(t, e.pool, `UPDATE client_orgs SET active = true`)

	// A realm no longer configured takes no new site.
	gone := newEnv(t, func(c *config.Config) {
		c.VendorRealm = realmV
		c.KeycloakRealms = slices.DeleteFunc(c.KeycloakRealms, func(r string) bool { return r == realmD })
	})
	gone.wantCode(gone.do("POST", "/api/v1/sites", gone.web(realmV, "g-"+w.run, "admin"), "",
		map[string]any{"name": "x", "client_org_id": w.d}), 400, "client_realm_unknown", "unlisted realm")

	// Employee IDs are unique in the realm of the guard's site, not the caller's.
	guard := func(tok, site, id string) resp {
		return e.do("POST", "/api/v1/guards", tok, "", map[string]any{"name": "G", "site_id": site, "employee_id": id})
	}
	id := "EMP-" + w.run
	e.expect(guard(w.dedAdmin, w.d1, id), 201, "first in D")
	e.wantCode(guard(w.admin, site.str("id"), id), 409, "employee_id_taken", "vendor admin duplicating in D")
	mine := e.expect(guard(w.admin, w.a1, id), 201, "same number in the vendor realm").str("id")

	// Choice G: vendor staff may move a guard between clients' sites.
	move := func(tok, site string) resp {
		return e.do("PUT", "/api/v1/guards/"+mine, tok, "", map[string]any{"name": "G", "site_id": site})
	}
	e.expect(move(w.admin, w.b1), 200, "between clients")
	e.expect(move(w.dedAdmin, w.d1), 404, "a dedicated admin taking a vendor guard")
	e.expect(move(w.webSites(realmV, "lg-"+w.run, []string{w.b1}, "admin"), w.a1), 404, "to a site not listed")
}

// The export log is the site's: the vendor's exports show for the site's own
// admin, and "admin" of two realms stay distinct.
func TestExportLogAndAuditAcrossRealms(t *testing.T) {
	w := newWorld(clientsEnv(t))
	e := w.env
	export := "/api/v1/sites/" + w.d1 + "/chain/export?from=" + today() + "&to=" + today()
	code, _, raw := e.raw("GET", export, w.admin, nil)
	if code != 200 {
		t.Fatalf("export: %d %.200s", code, raw)
	}
	for who, tok := range map[string]string{"its admin": w.dedAdmin, "the vendor": w.admin} {
		rows := e.expect(e.do("GET", "/api/v1/sites/"+w.d1+"/chain/exports", tok, "", nil), 200, who).obj()["rows"].([]any)
		if len(rows) != 1 || rows[0].(map[string]any)["actor"] != realmV+"/w-admin-"+w.run {
			t.Errorf("%s sees %v", who, rows)
		}
	}
	var realm string
	if err := e.pool.QueryRow(context.Background(), `SELECT realm FROM export_audit WHERE site_id = $1`, w.d1).Scan(&realm); err != nil || realm != realmD {
		t.Errorf("export realm = %q %v", realm, err)
	}

	// Audit: the vendor reads every realm, a realm only its own.
	audit := "/api/v1/audit?resource_type=sites&limit=500"
	all := e.expect(e.do("GET", audit, w.admin, "", nil), 200, "audit").raw
	own := e.expect(e.do("GET", audit, w.dedAdmin, "", nil), 200, "audit").raw
	if !bodyHas(all, "w-ded-"+w.run) || !bodyHas(all, "w-admin-"+w.run) {
		t.Error("the vendor admin does not read both realms")
	}
	if bodyHas(own, "w-admin-"+w.run) {
		t.Error("a dedicated admin reads the vendor's audit rows")
	}
}

// Sites without a client are added up per realm, as their targets are.
func TestScorecardKeepsRealmsApart(t *testing.T) {
	w := newWorld(clientsEnv(t))
	e := w.env
	other := e.newSite(e.web(realm1, "sc-"+w.run, "admin"), map[string]any{"name": "other realm " + w.run}).str("id")
	r := e.expect(e.do("GET", "/api/v1/reports/scorecard?site_id="+w.free, w.admin, "", nil), 200, "scorecard").raw
	if !bodyHas(r, w.free) || bodyHas(r, other) {
		t.Errorf("scorecard of an ungrouped vendor site = %.600s", r)
	}
}

// Pushes: vendor staff also get the events of other realms, narrowed by "sites".
func TestPushReachesVendorStaffAcrossRealms(t *testing.T) {
	w := pushWorld(t)
	e := w.env
	sd := e.newFieldSite(realmD, w.dedAdmin, "vs push "+w.run)
	names := map[string]string{}
	user := func(name, realm string, extra map[string]any, role string) {
		names[w.subscribe(e.claims(realm, name+"-"+w.run, extra, role))] = name
	}
	user("admin", realmV, nil, "admin")
	user("supervisor", realmV, nil, "supervisor")
	user("onD", realmV, map[string]any{"sites": []string{sd.site}}, "supervisor")
	user("onA", realmV, map[string]any{"sites": []string{w.a1}}, "supervisor")
	user("reader", realmV, map[string]any{"sites": []string{sd.site}}, "client-readonly")
	user("clientA", realmV, bound([]string{w.a}, []string{"by-client"}), "client-readonly")
	user("dedStaff", realmD, nil, "supervisor")
	user("elsewhere", realm1, nil, "admin")
	user("adminOnA", realmV, map[string]any{"sites": []string{w.a1}}, "admin")
	user("forged", realmV, nil, "admin")
	// A snapshot naming the other realm's client: no product path writes it, and
	// the send must not depend on that (D-098).
	ownerExec(t, e.pool, `UPDATE push_users SET client_org_id = '`+w.d+`', all_client_sites = true
		WHERE keycloak_user_id = 'forged-`+w.run+`'`)

	got := func() []string {
		out := []string{}
		for _, id := range w.raise(sd) {
			out = append(out, names[id])
		}
		return out
	}
	if g := got(); !sameSet(g, "admin", "supervisor", "onD", "dedStaff") {
		t.Errorf("push of a dedicated site = %v", g)
	}

	// An event without a site (a tablet waiting) reaches unrestricted vendor
	// admins only.
	w.register(realmD, "push-wait "+w.run)
	var pending []string
	rows, err := e.pool.Query(context.Background(), `SELECT recipient FROM notification_log
		WHERE channel = 'webpush' AND event_type = 'device_pending' AND subject LIKE '%push-wait ' || $1 || '%'`, w.run)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		pending = append(pending, names[s])
	}
	if !sameSet(pending, "admin") {
		t.Errorf("push of a waiting tablet = %v", pending)
	}

	// A vendor realm that is some client's own counts as unset.
	ownerExec(t, e.pool, `UPDATE client_orgs SET home_realm = '`+realmV+`' WHERE id = '`+w.b+`'`)
	if g := got(); !sameSet(g, "dedStaff") {
		t.Errorf("push with an unusable vendor realm = %v", g)
	}
}
