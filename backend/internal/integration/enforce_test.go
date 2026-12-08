//go:build integration

package integration

import (
	"context"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/securepatrol/backend/internal/config"
)

// Enforcement of client companies (TAQ-25 design PR 3): the access table of
// docs/design-taq-25-multi-client.md section 2, push recipients and the
// deactivation of a client.

// claims is a web token with extra claims ("sites", "client_org"); a nil value
// leaves the claim out.
func (e *env) claims(realm, user string, extra map[string]any, roles ...string) string {
	e.t.Helper()
	m := jwt.MapClaims{
		"iss": issuer + realm, "sub": user, "preferred_username": user, "azp": "securepatrol-web", "typ": "Bearer",
		"exp": time.Now().Add(time.Hour).Unix(), "roles": roles,
	}
	for k, v := range extra {
		if v != nil {
			m[k] = v
		}
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, m)
	tok.Header["kid"] = "k1"
	s, err := tok.SignedString(e.key)
	if err != nil {
		e.t.Fatal(err)
	}
	return s
}

func bound(client any, sites any) map[string]any {
	return map[string]any{"client_org": client, "sites": sites}
}

// world is two clients inside the vendor realm and one with its own realm.
type world struct {
	*env
	run                  string
	admin, dedAdmin      string // vendor admin, admin of the dedicated realm
	a, b, d              string // clients
	a1, a2, b1, free, d1 string // sites; free has no client
}

func newWorld(e *env) *world {
	e.t.Helper()
	w := &world{env: e, run: uuid.NewString()[:8]}
	w.admin = e.web(realmV, "w-admin-"+w.run, "admin")
	w.dedAdmin = e.web(realmD, "w-ded-"+w.run, "admin")
	w.a = e.newClient(w.admin, "A "+w.run, "")
	w.b = e.newClient(w.admin, "B "+w.run, "")
	w.d = e.newClient(w.admin, "D "+w.run, realmD)
	site := func(admin, name string, client any) string {
		body := map[string]any{"name": name + " " + w.run}
		if client != nil {
			body["client_org_id"] = client
		}
		return e.newSite(admin, body).str("id")
	}
	w.a1, w.a2 = site(w.admin, "a1", w.a), site(w.admin, "a2", w.a)
	w.b1, w.free = site(w.admin, "b1", w.b), site(w.admin, "free", nil)
	w.d1 = site(w.dedAdmin, "d1", nil)
	return w
}

// ours are the world's sites a token sees in GET /sites, by short name. Other
// tests leave sites in the shared realms.
func (w *world) ours(token string) []string {
	w.t.Helper()
	r := w.expect(w.do("GET", "/api/v1/sites", token, "", nil), 200, "sites")
	names := map[string]string{w.a1: "a1", w.a2: "a2", w.b1: "b1", w.free: "free", w.d1: "d1"}
	got := []string{}
	for _, it := range r.list() {
		if n, ok := names[it.(map[string]any)["id"].(string)]; ok {
			got = append(got, n)
		}
	}
	slices.Sort(got)
	// GET /sites/:id agrees with the list.
	for id, n := range names {
		want := 404
		if slices.Contains(got, n) {
			want = 200
		}
		w.expect(w.do("GET", "/api/v1/sites/"+id, token, "", nil), want, "get "+n)
	}
	return got
}

func (w *world) wantSites(token, what string, want ...string) {
	w.t.Helper()
	if got := w.ours(token); !sameSet(got, want...) {
		w.t.Errorf("%s sees %v, want %v", what, got, want)
	}
}

func (w *world) roles(token string) []string {
	w.t.Helper()
	out := []string{}
	for _, r := range w.expect(w.do("GET", "/api/v1/me", token, "", nil), 200, "me").obj()["roles"].([]any) {
		out = append(out, r.(string))
	}
	return out
}

func TestAccessTableOfClientCompanies(t *testing.T) {
	w := newWorld(clientsEnv(t))
	reader := func(realm, user string, extra map[string]any) string {
		return w.claims(realm, user+"-"+w.run, extra, "client-readonly")
	}
	byClient := []string{"by-client"}
	one := []string{w.a}

	w.wantSites(reader(realmV, "all", bound(one, byClient)), "by-client", "a1", "a2")
	w.wantSites(reader(realmV, "str", bound(w.a, byClient)), "a single-valued claim", "a1", "a2")
	w.wantSites(reader(realmV, "narrow", bound(one, []string{w.a1})), "narrowed", "a1")
	w.wantSites(reader(realmV, "mix-foreign", bound(one, []string{w.a1, w.b1})), "a foreign ID is ignored", "a1")
	w.wantSites(reader(realmV, "foreign", bound(one, []string{w.b1, w.free})), "only foreign IDs")

	for name, extra := range map[string]map[string]any{
		"sites missing":           bound(one, nil),
		"sites empty":             bound(one, []string{}),
		"sites garbage":           bound(one, []string{"garbage"}),
		"sites mixed with word":   bound(one, []string{"by-client", w.a1}),
		"sites partly garbage":    bound(one, []string{w.a1, "garbage"}),
		"claim empty list":        bound([]string{}, byClient),
		"claim empty string":      bound("", byClient),
		"claim not an ID":         bound([]string{"acme"}, byClient),
		"claim two clients":       bound([]string{w.a, w.b}, byClient),
		"claim unknown client":    bound([]string{uuid.NewString()}, byClient),
		"claim a number":          bound(7, byClient),
		"by-client without claim": {"sites": byClient},
	} {
		w.wantSites(reader(realmV, "none-"+name, extra), name)
	}

	// The claim drops every other role, so a client never acts as staff.
	both := w.claims(realmV, "both-"+w.run, bound(one, byClient), "admin", "supervisor", "platform-admin", "client-readonly")
	if got := w.roles(both); !sameSet(got, "client-readonly") {
		t.Errorf("roles with a client_org claim = %v", got)
	}
	w.wantSites(both, "claim plus admin", "a1", "a2")
	w.expect(w.do("GET", "/api/v1/guards", both, "", nil), 403, "staff route")
	w.expect(w.do("GET", "/api/v1/clients", both, "", nil), 403, "clients")
	if got := w.roles(w.claims(realmV, "adm-"+w.run, bound(one, byClient), "admin")); len(got) != 0 {
		t.Errorf("admin with a claim keeps %v", got)
	}
	me := w.expect(w.do("GET", "/api/v1/me", both, "", nil), 200, "me").obj()
	if me["client_org"] != w.a || me["sites_restricted"] != true || len(me["sites"].([]any)) < 2 {
		t.Errorf("me = %v", me)
	}

	// A claim naming another realm's client gives no site there either.
	other := w.expect(w.do("GET", "/api/v1/me", reader(realmD, "cross", bound(one, byClient)), "", nil), 200, "me").obj()
	if got := other["sites"].([]any); len(got) != 0 {
		t.Errorf("me of a claim from another realm = %v", got)
	}

	// Vendor realm without a claim: staff see the realm, anyone else only what
	// is listed.
	for _, role := range []string{"admin", "supervisor", "hr"} {
		w.wantSites(w.web(realmV, role+"-"+w.run, role), "vendor "+role, "a1", "a2", "b1", "free", "d1")
	}
	w.wantSites(w.webSites(realmV, "supl-"+w.run, []string{w.b1, w.d1}, "supervisor"), "limited supervisor", "b1", "d1")
	w.wantSites(w.webSites(realmV, "readd-"+w.run, []string{w.d1}, "client-readonly"), "vendor reader listing another realm")
	w.wantSites(w.web(realmV, "unbound-"+w.run, "client-readonly"), "unbound vendor reader")
	w.wantSites(w.webSites(realmV, "listed-"+w.run, []string{w.a2}, "client-readonly"), "listed vendor reader", "a2")

	// A dedicated realm: its readers see its own client's and ungrouped sites,
	// so a stray assignment shows them nothing foreign; staff are unchanged.
	stray := w.newSite(w.dedAdmin, map[string]any{"name": "stray " + w.run}).str("id")
	loose := w.newSite(w.dedAdmin, map[string]any{"name": "loose " + w.run}).str("id")
	ownerExec(t, w.pool, `UPDATE sites SET client_org_id = '`+w.a+`' WHERE id = '`+stray+`'`,
		`UPDATE sites SET client_org_id = NULL WHERE id = '`+loose+`'`)
	dr := w.web(realmD, "dr-"+w.run, "client-readonly")
	w.wantSites(dr, "dedicated reader", "d1")
	w.expect(w.do("GET", "/api/v1/sites/"+loose, dr, "", nil), 200, "ungrouped site of the realm")
	w.expect(w.do("GET", "/api/v1/sites/"+stray, dr, "", nil), 404, "another client's site in the realm")
	w.expect(w.do("GET", "/api/v1/sites/"+stray, w.web(realmD, "ds-"+w.run, "supervisor"), "", nil), 200, "staff of the realm")
	w.wantSites(w.webSites(realmD, "drl-"+w.run, []string{stray}, "client-readonly"), "listed foreign site")

	// An inactive client: nobody holding it sees anything.
	ownerExec(t, w.pool, `UPDATE client_orgs SET active = false WHERE id IN ('`+w.a+`', '`+w.d+`')`)
	w.wantSites(reader(realmV, "gone", bound(one, byClient)), "claim of an inactive client")
	w.wantSites(w.web(realmD, "dr2-"+w.run, "client-readonly"), "reader of an inactive client's realm")
	w.wantSites(w.dedAdmin, "its staff", "d1")
}

// The dedicated-realm rows hold with VENDOR_REALM empty, and a VENDOR_REALM
// pointing at a client's realm gives nobody more.
func TestAccessWithoutAUsableVendorRealm(t *testing.T) {
	w := newWorld(clientsEnv(t))
	ownerExec(t, w.pool, `UPDATE client_orgs SET active = false WHERE id = '`+w.d+`'`)
	off := newEnv(t)
	ow := *w
	ow.env = off
	ow.wantSites(off.web(realmD, "off-dr", "client-readonly"), "inactive client, no vendor realm")
	ow.wantSites(off.web(realmV, "off-vr", "client-readonly"), "former vendor realm reader", "free")
	ownerExec(t, w.pool, `UPDATE client_orgs SET active = true`)

	wrong := newEnv(t, func(c *config.Config) { c.VendorRealm = realmD })
	ww := *w
	ww.env = wrong
	ww.wantSites(wrong.web(realmD, "wrong-staff", "admin"), "staff of the mistaken vendor realm", "d1")
	ww.wantSites(wrong.web(realmD, "wrong-reader", "client-readonly"), "its reader", "d1")
}

// Every route a client user's role allows stays inside that client's sites.
func TestRouteMatrixAsClientUser(t *testing.T) {
	s3 := &fakeS3{objs: map[string]fakeObj{}}
	srv := httptest.NewServer(s3)
	defer srv.Close()
	// realm3 is the vendor here, so the matrix tenants are its sites.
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
	adminA, adminB := e.web(realm3, "cm-admin-a", "admin"), e.web(realm4, "cm-admin-b", "admin")
	own := e.newTenant(realm3, adminA, "cm-own")
	sibling := e.newTenant(realm3, adminA, "cm-sib")
	other := e.newTenant(realm4, adminB, "cm-oth")
	// The tenants queue e-mails to an SMTP server nobody answers. This test runs
	// before the delivery tests, whose worker would wait on them.
	t.Cleanup(func() {
		if _, err := e.pool.Exec(context.Background(), `DELETE FROM notification_log WHERE status = 'queued' AND site_id = ANY($1)`,
			[]string{own.site, sibling.site, other.site}); err != nil {
			t.Error(err)
		}
	})
	mine, theirs := e.newClient(adminA, "cm mine", ""), e.newClient(adminA, "cm theirs", "")
	e.expect(e.setClient(adminA, own.site, mine), 200, "group own")
	e.expect(e.setClient(adminA, sibling.site, theirs), 200, "group sibling")
	token := e.claims(realm3, "cm-client", bound([]string{mine}, []string{"by-client"}), "client-readonly")

	allowed := 0
	for _, c := range scopedRoutes(today, from, to) {
		if c.tablet {
			continue
		}
		method, _, _ := strings.Cut(c.route, " ")
		send := func(ids *tenant) resp {
			var body any
			if c.body != nil {
				body = ids.fillAny(c.body)
			}
			return e.do(method, "/api/v1"+ids.fill(c.path), token, "", body)
		}
		// Foreign first, as in TestRouteMatrix.
		for _, f := range []*tenant{sibling, other} {
			if r := send(f); r.status != 404 && r.status != 403 {
				t.Errorf("%s with %s IDs: %d %.200s, want 404 or 403", c.route, f.mark, r.status, r.raw)
			}
		}
		r := send(own)
		if r.status == 403 && r.str("code") == "" {
			continue // the role may not call this route at all
		}
		allowed++
		want, has := c.own, c.has
		if want == 0 {
			want = 200
		}
		if has == "" {
			has = "{mark}"
		}
		if r.status != want || has != "-" && !bodyHas(r.raw, own.fill(has)) {
			t.Errorf("%s own: %d %.300s, want %d with %s", c.route, r.status, r.raw, want, has)
		}
	}
	if allowed < 20 {
		t.Errorf("only %d routes were open to the client user: the matrix proves too little", allowed)
	}
	list := e.expect(e.do("GET", "/api/v1/sites", token, "", nil), 200, "sites").raw
	if !bodyHas(list, own.site) || bodyHas(list, sibling.site) || bodyHas(list, other.site) {
		t.Errorf("GET /sites = %.400s", list)
	}
}

func TestInactiveClient(t *testing.T) {
	w := newWorld(clientsEnv(t))
	e := w.env
	ctx := context.Background()
	deactivate := "/api/v1/clients/" + w.a + "/deactivate"
	e.wantCode(e.do("PATCH", deactivate, w.admin, "", nil), 409, "client_has_active_sites", "with active sites")
	for _, tok := range []string{w.dedAdmin, e.webSites(realmV, "lim-"+w.run, []string{w.a1}, "admin")} {
		e.wantCode(e.do("PATCH", deactivate, tok, "", nil), 403, "vendor_admin_required", "not a vendor admin")
		e.wantCode(e.do("PATCH", "/api/v1/clients/"+w.a+"/activate", tok, "", nil), 403, "vendor_admin_required", "activate")
	}

	// A guard, a tablet, a template and a past shift at a1, before it closes.
	fs := e.newFieldSite(realmV, w.admin, "closing "+w.run)
	e.expect(e.setClient(w.admin, fs.site, w.a), 200, "group")
	tpl := e.expect(e.do("POST", "/api/v1/shift-templates", w.admin, "", map[string]any{
		"site_id": fs.site, "guard_id": fs.guard, "start_time": "08:00", "end_time": "16:00",
		"weekdays": []int{1, 2, 3, 4, 5, 6, 7}, "valid_from": time.Now().UTC().Format("2006-01-02")}), 201, "template")
	template := tpl.obj()["template"].(map[string]any)["id"].(string)
	var shift string
	if err := e.pool.QueryRow(ctx, `INSERT INTO shifts (guard_id, site_id, start_time, end_time)
		VALUES ($1, $2, now() - interval '2 days', now() - interval '2 days' + interval '8 hours') RETURNING id`,
		fs.guard, fs.site).Scan(&shift); err != nil {
		t.Fatal(err)
	}
	var device string
	if err := e.pool.QueryRow(ctx, `UPDATE devices SET status = 'revoked' WHERE site_id = $1 RETURNING id`, fs.site).Scan(&device); err != nil {
		t.Fatal(err)
	}
	ownerExec(t, e.pool, `DELETE FROM shifts WHERE site_id = '`+fs.site+`' AND start_time > now()`)
	for _, s := range []string{w.a1, w.a2, fs.site} {
		e.expect(e.do("PATCH", "/api/v1/sites/"+s+"/deactivate", w.admin, "", nil), 200, "deactivate site")
	}

	// The generator leaves deactivated sites alone, client or not.
	if err := e.sched.GenerateShifts(ctx); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM shifts WHERE site_id = $1 AND start_time > now()`, fs.site); n != 0 {
		t.Fatalf("%d shifts generated for a deactivated site", n)
	}

	// A deactivated site still takes a tablet and a shift while its client is
	// active; the client cannot close over them (their SOS would reach it).
	e.expect(e.do("PUT", "/api/v1/devices/"+device, w.admin, "", map[string]any{"status": "active", "site_id": fs.site}), 200, "tablet back")
	e.wantCode(e.do("PATCH", deactivate, w.admin, "", nil), 409, "client_has_active_devices", "with an active tablet")
	e.expect(e.do("PUT", "/api/v1/devices/"+device, w.admin, "", map[string]any{"status": "revoked", "site_id": fs.site}), 200, "revoke")
	late := e.expect(e.do("POST", "/api/v1/shifts", w.admin, "", map[string]any{"site_id": fs.site, "guard_id": fs.guard,
		"start_time": rfc(time.Now().Add(24 * time.Hour)), "end_time": rfc(time.Now().Add(32 * time.Hour))}), 201, "late shift").str("id")
	e.wantCode(e.do("PATCH", deactivate, w.admin, "", nil), 409, "client_has_future_shifts", "with a future shift")
	e.expect(e.do("DELETE", "/api/v1/shifts/"+late, w.admin, "", nil), 204, "delete it")

	r := e.expect(e.do("PATCH", deactivate, w.admin, "", nil), 200, "deactivate client")
	if r.obj()["active"] != false {
		t.Fatalf("client = %s", r.raw)
	}
	refused := func(what string, r resp) {
		t.Helper()
		e.wantCode(r, 409, "client_inactive", what)
	}
	future := rfc(time.Now().Add(72 * time.Hour))
	end := rfc(time.Now().Add(80 * time.Hour))
	refused("reactivate a site", e.do("PATCH", "/api/v1/sites/"+w.a1+"/activate", w.admin, "", nil))
	refused("new site", e.do("POST", "/api/v1/sites", w.admin, "", map[string]any{"name": "n " + w.run, "client_org_id": w.a}))
	refused("group a site under it", e.setClient(w.admin, w.free, w.a))
	for _, status := range []string{"pending", "active"} {
		refused("tablet "+status, e.do("PUT", "/api/v1/devices/"+device, w.admin, "", map[string]any{"status": status, "site_id": fs.site}))
	}
	e.expect(e.do("PUT", "/api/v1/devices/"+device, w.admin, "", map[string]any{"status": "revoked", "site_id": fs.site}), 200, "revoking stays possible")
	body := map[string]any{"site_id": fs.site, "guard_id": fs.guard, "start_time": future, "end_time": end}
	refused("new shift", e.do("POST", "/api/v1/shifts", w.admin, "", body))
	refused("move a shift", e.do("PUT", "/api/v1/shifts/"+shift, w.admin, "", body))
	tplBody := map[string]any{"site_id": fs.site, "guard_id": fs.guard, "start_time": "09:00", "end_time": "17:00",
		"weekdays": []int{1}, "valid_from": time.Now().UTC().Format("2006-01-02")}
	refused("new template", e.do("POST", "/api/v1/shift-templates", w.admin, "", tplBody))
	refused("change a template", e.do("PUT", "/api/v1/shift-templates/"+template, w.admin, "", tplBody))
	tplBody["active"] = false
	e.expect(e.do("PUT", "/api/v1/shift-templates/"+template, w.admin, "", tplBody), 200, "disabling a template stays possible")

	// Vendor staff keep the history and can still export it.
	span := "from=" + time.Now().AddDate(0, 0, -2).Format("2006-01-02") + "&to=" + time.Now().Format("2006-01-02")
	e.expect(e.do("GET", "/api/v1/sites/"+fs.site+"/chain/export?"+span, w.admin, "", nil), 200, "export")
	w.wantSites(e.claims(realmV, "cu-"+w.run, bound([]string{w.a}, []string{"by-client"}), "client-readonly"), "its user")

	// A dedicated realm's admin cannot add sites for an inactive client either.
	e.expect(e.do("PATCH", "/api/v1/sites/"+w.d1+"/deactivate", w.dedAdmin, "", nil), 200, "deactivate d1")
	// Sites other tests left in the shared realm became D's too.
	ownerExec(t, e.pool, `UPDATE sites SET active = false WHERE client_org_id = '`+w.d+`'`,
		`UPDATE devices SET status = 'revoked' WHERE site_id IN (SELECT id FROM sites WHERE client_org_id = '`+w.d+`')`,
		`DELETE FROM shifts WHERE start_time > now() AND site_id IN (SELECT id FROM sites WHERE client_org_id = '`+w.d+`')`)
	e.expect(e.do("PATCH", "/api/v1/clients/"+w.d+"/deactivate", w.admin, "", nil), 200, "deactivate D")
	refused("site in an inactive client's realm", e.do("POST", "/api/v1/sites", w.dedAdmin, "", map[string]any{"name": "more " + w.run}))

	// Reactivation needs the home realm to be configured again (I2).
	gone := newEnv(t, func(c *config.Config) { c.VendorRealm = realmV; c.KeycloakRealms = []string{realmV} })
	gone.wantCode(gone.do("PATCH", "/api/v1/clients/"+w.d+"/activate", gone.web(realmV, "g", "admin"), "", nil),
		400, "client_realm_unknown", "realm no longer listed")
	e.expect(e.do("PATCH", "/api/v1/clients/"+w.a+"/activate", w.admin, "", nil), 200, "activate client")
	e.expect(e.do("PATCH", "/api/v1/sites/"+w.a1+"/activate", w.admin, "", nil), 200, "activate site")
}

// A tablet or shift being added while the client is deactivated waits for it,
// and is then refused.
func TestOpeningWaitsForADeactivation(t *testing.T) {
	w := newWorld(clientsEnv(t))
	e := w.env
	ctx := context.Background()
	fs := e.newFieldSite(realmV, w.admin, "race "+w.run)
	e.expect(e.setClient(w.admin, fs.site, w.a), 200, "group")
	var device string
	if err := e.pool.QueryRow(ctx, `SELECT id FROM devices WHERE site_id = $1`, fs.site).Scan(&device); err != nil {
		t.Fatal(err)
	}
	shift := map[string]any{"site_id": fs.site, "guard_id": fs.guard,
		"start_time": rfc(time.Now().Add(24 * time.Hour)), "end_time": rfc(time.Now().Add(32 * time.Hour))}
	existing := e.expect(e.do("POST", "/api/v1/shifts", w.admin, "", shift), 201, "shift").str("id")
	tpl := map[string]any{"site_id": fs.site, "guard_id": fs.guard, "start_time": "09:00", "end_time": "17:00",
		"weekdays": []int{1}, "valid_from": time.Now().UTC().Format("2006-01-02")}
	template := e.expect(e.do("POST", "/api/v1/shift-templates", w.admin, "", tpl), 201, "template").
		obj()["template"].(map[string]any)["id"].(string)

	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"PUT", "/api/v1/devices/" + device, map[string]any{"status": "active", "site_id": fs.site}},
		{"POST", "/api/v1/shifts", shift},
		{"PUT", "/api/v1/shifts/" + existing, shift},
		{"POST", "/api/v1/shift-templates", tpl},
		{"PUT", "/api/v1/shift-templates/" + template, tpl},
	} {
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE client_orgs SET active = false WHERE id = $1`, w.a); err != nil {
			t.Fatal(err)
		}
		done := make(chan resp, 1)
		go func() { done <- e.do(c.method, c.path, w.admin, "", c.body) }()
		select {
		case r := <-done:
			t.Errorf("%s %s did not wait: %d", c.method, c.path, r.status)
			done <- r
		case <-time.After(300 * time.Millisecond):
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		e.wantCode(<-done, 409, "client_inactive", c.method+" "+c.path)
		ownerExec(t, e.pool, `UPDATE client_orgs SET active = true WHERE id = '`+w.a+`'`)
	}
}
