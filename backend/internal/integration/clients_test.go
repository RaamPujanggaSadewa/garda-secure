//go:build integration

package integration

import (
	"bytes"
	"context"
	"strings"
	"testing"

	dto "github.com/prometheus/client_model/go"
	"github.com/rs/zerolog"

	"github.com/securepatrol/backend/internal/config"
	"github.com/securepatrol/backend/internal/jobs"
	"github.com/securepatrol/backend/internal/metrics"
)

// Client companies inside one vendor (TAQ-25 design PR 2): /clients, which
// client a site belongs to, and who may say so. No access rule changes here.

// clientsEnv is an env with VENDOR_REALM set. Client companies are install-wide
// and a home realm is unique, so they are removed after the test.
func clientsEnv(t *testing.T, opts ...func(*config.Config)) *env {
	t.Helper()
	e := newEnv(t, append([]func(*config.Config){func(c *config.Config) { c.VendorRealm = realmV }}, opts...)...)
	wipe := func() { ownerExec(t, e.pool, `UPDATE sites SET client_org_id = NULL`, `DELETE FROM client_orgs`) }
	wipe()
	t.Cleanup(wipe)
	return e
}

func (e *env) newClient(admin, name, homeRealm string) string {
	e.t.Helper()
	body := map[string]any{"name": name}
	if homeRealm != "" {
		body["home_realm"] = homeRealm
	}
	return e.expect(e.do("POST", "/api/v1/clients", admin, "", body), 201, "create client "+name).str("id")
}

func (e *env) newSite(admin string, body map[string]any) resp {
	e.t.Helper()
	return e.expect(e.do("POST", "/api/v1/sites", admin, "", body), 201, "create site")
}

func (e *env) setClient(admin, site string, client any) resp {
	e.t.Helper()
	return e.do("PUT", "/api/v1/sites/"+site+"/client", admin, "", map[string]any{"client_org_id": client})
}

// siteClient is the stored client of a site, "" for none.
func (e *env) siteClient(site string) string {
	e.t.Helper()
	var id string
	if err := e.pool.QueryRow(context.Background(),
		`SELECT coalesce(client_org_id::text, '') FROM sites WHERE id = $1`, site).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *env) wantCode(r resp, status int, code, what string) {
	e.t.Helper()
	if r.status != status || r.str("code") != code {
		e.t.Fatalf("%s: %d %s, want %d %q", what, r.status, r.raw, status, code)
	}
}

func TestClientsAreOffWithoutAVendorRealm(t *testing.T) {
	e := newEnv(t)
	admin := e.web(realmV, "cl-off", "admin")
	site := e.newSite(admin, map[string]any{"name": "off site"}).str("id")
	e.wantCode(e.do("GET", "/api/v1/clients", admin, "", nil), 409, "clients_disabled", "list")
	e.wantCode(e.do("GET", "/api/v1/clients/preview?home_realm="+realmD, admin, "", nil), 409, "clients_disabled", "preview")
	e.wantCode(e.do("POST", "/api/v1/clients", admin, "", map[string]any{"name": "x"}), 409, "clients_disabled", "create")
	e.wantCode(e.setClient(admin, site, nil), 409, "clients_disabled", "assign")
	e.wantCode(e.do("POST", "/api/v1/sites", admin, "", map[string]any{
		"name": "named", "client_org_id": "11111111-1111-1111-1111-111111111111"}), 409, "clients_disabled", "site naming a client")
}

// VENDOR_REALM pointing at a client's own realm would give that client's staff
// everything: it counts as unset, also when that client is inactive.
func TestVendorRealmThatIsAClientsHomeRealmCountsAsUnset(t *testing.T) {
	e := clientsEnv(t)
	e.newClient(e.web(realmV, "cl-v", "admin"), "Home", realmD)
	wrong := newEnv(t, func(c *config.Config) { c.VendorRealm = realmD })
	admin := wrong.web(realmD, "cl-d", "admin")
	wrong.wantCode(wrong.do("GET", "/api/v1/clients", admin, "", nil), 409, "clients_disabled", "active client")
	ownerExec(t, e.pool, `UPDATE client_orgs SET active = false`)
	wrong.wantCode(wrong.do("GET", "/api/v1/clients", admin, "", nil), 409, "clients_disabled", "inactive client")
}

func TestOnlyAnUnrestrictedVendorAdminManagesClients(t *testing.T) {
	e := clientsEnv(t)
	admin := e.web(realmV, "cl-admin", "admin")
	client := e.newClient(admin, "Acme", "")
	site := e.newSite(admin, map[string]any{"name": "acme gate"}).str("id")
	other := e.newSite(e.web(realm1, "cl-r1", "admin"), map[string]any{"name": "r1 gate"}).str("id")

	for name, tok := range map[string]string{
		"site-limited vendor admin": e.webSites(realmV, "cl-lim", []string{site}, "admin"),
		"admin of another realm":    e.web(realm1, "cl-r1b", "admin"),
	} {
		e.wantCode(e.do("GET", "/api/v1/clients", tok, "", nil), 403, "vendor_admin_required", name+" list")
		e.wantCode(e.do("GET", "/api/v1/clients/preview?home_realm="+realmD, tok, "", nil), 403, "vendor_admin_required", name+" preview")
		e.wantCode(e.do("POST", "/api/v1/clients", tok, "", map[string]any{"name": name}), 403, "vendor_admin_required", name+" create")
		e.wantCode(e.do("PUT", "/api/v1/clients/"+client, tok, "", map[string]any{"name": name}), 403, "vendor_admin_required", name+" rename")
		e.wantCode(e.do("POST", "/api/v1/sites", tok, "", map[string]any{"name": name, "client_org_id": client}),
			403, "vendor_admin_required", name+" new site naming a client")
	}
	e.wantCode(e.setClient(e.webSites(realmV, "cl-lim", []string{site}, "admin"), site, client),
		403, "vendor_admin_required", "site-limited assign")
	e.wantCode(e.setClient(e.web(realm1, "cl-r1b", "admin"), other, client), 403, "vendor_admin_required", "foreign assign")
	for _, role := range []string{"supervisor", "hr", "client-readonly"} {
		tok := e.web(realmV, "cl-"+role, role)
		e.expect(e.do("GET", "/api/v1/clients", tok, "", nil), 403, role+" list")
		e.expect(e.setClient(tok, site, client), 403, role+" assign")
	}
	// The vendor admin reaches another realm's site, but a client's sites stay in
	// its own realm.
	e.wantCode(e.setClient(admin, other, client), 409, "client_realm_mismatch", "another realm's site")
	if got := e.siteClient(site); got != "" {
		t.Fatalf("a refused call assigned the site to %s", got)
	}
}

func TestCreateAndRenameClients(t *testing.T) {
	e := clientsEnv(t)
	admin := e.web(realmV, "cl-admin", "admin")
	r1 := e.web(realm1, "cl-r1", "admin")
	d := e.web(realmD, "cl-d", "admin")

	// A dedicated realm with two sites, one of them deactivated; a site elsewhere.
	first := e.newSite(d, map[string]any{"name": "d one", "client_id": "PT Dedicated"}).str("id")
	second := e.newSite(d, map[string]any{"name": "d two", "client_id": "PT Dedikasi"}).str("id")
	e.expect(e.do("PATCH", "/api/v1/sites/"+second+"/deactivate", d, "", nil), 200, "deactivate")
	elsewhere := e.newSite(r1, map[string]any{"name": "r1 site"}).str("id")

	pre := e.expect(e.do("GET", "/api/v1/clients/preview?home_realm="+realmD, admin, "", nil), 200, "preview")
	if n, _ := pre.obj()["site_count"].(float64); n < 2 {
		t.Fatalf("preview = %s", pre.raw)
	}
	for _, text := range []string{`"PT Dedicated"`, `"PT Dedikasi"`} {
		if !strings.Contains(string(pre.raw), text) {
			t.Fatalf("preview lacks %s: %s", text, pre.raw)
		}
	}
	if e.siteClient(first) != "" {
		t.Fatal("the preview wrote")
	}

	e.wantCode(e.do("POST", "/api/v1/clients", admin, "", map[string]any{"name": " "}), 400, "name_required", "no name")
	e.wantCode(e.do("POST", "/api/v1/clients", admin, "", map[string]any{"name": "x", "home_realm": "nope"}),
		400, "client_realm_unknown", "unlisted realm")
	e.wantCode(e.do("POST", "/api/v1/clients", admin, "", map[string]any{"name": "x", "home_realm": realmV}),
		400, "client_realm_vendor", "the vendor realm")
	e.wantCode(e.do("GET", "/api/v1/clients/preview?home_realm="+realmV, admin, "", nil), 400, "client_realm_vendor", "preview vendor")

	ded := e.newClient(admin, "PT Dedicated", realmD)
	for _, s := range []string{first, second} {
		if got := e.siteClient(s); got != ded {
			t.Fatalf("site %s of the home realm has client %q", s, got)
		}
	}
	if e.siteClient(elsewhere) != "" {
		t.Fatal("a site of another realm was assigned")
	}
	e.wantCode(e.do("POST", "/api/v1/clients", admin, "", map[string]any{"name": "pt dedicated"}),
		409, "client_name_taken", "name in another case")
	e.wantCode(e.do("POST", "/api/v1/clients", admin, "", map[string]any{"name": "y", "home_realm": realmD}),
		409, "client_realm_taken", "same realm twice")
	e.wantCode(e.do("GET", "/api/v1/clients/preview?home_realm="+realmD, admin, "", nil), 409, "client_realm_taken", "preview of a taken realm")

	// A realm that already holds another client's site (stored data gone wrong).
	local := e.newClient(admin, "Local", "")
	ownerExec(t, e.pool, `UPDATE sites SET client_org_id = '`+local+`' WHERE id = '`+elsewhere+`'`)
	e.wantCode(e.do("POST", "/api/v1/clients", admin, "", map[string]any{"name": "R1", "home_realm": realm1}),
		409, "client_realm_in_use", "realm with another client's site")
	e.wantCode(e.do("GET", "/api/v1/clients/preview?home_realm="+realm1, admin, "", nil), 409, "client_realm_in_use", "preview of it")

	e.expect(e.do("PUT", "/api/v1/clients/"+local, admin, "", map[string]any{"name": "Local Renamed", "home_realm": realm2}), 200, "rename")
	list := e.expect(e.do("GET", "/api/v1/clients", admin, "", nil), 200, "list")
	got := map[string]map[string]any{}
	for _, it := range list.list() {
		m := it.(map[string]any)
		got[m["name"].(string)] = m
	}
	if len(got) != 2 || got["Local Renamed"]["home_realm"] != nil || got["PT Dedicated"]["home_realm"] != realmD ||
		got["PT Dedicated"]["active"] != true {
		t.Fatalf("list = %s (a home realm never changes)", list.raw)
	}
	e.expect(e.do("PUT", "/api/v1/clients/11111111-1111-1111-1111-111111111111", admin, "", map[string]any{"name": "z"}), 404, "unknown client")
}

func TestNewSitesGetTheClientOfTheirRealm(t *testing.T) {
	e := clientsEnv(t)
	admin := e.web(realmV, "cl-admin", "admin")
	d := e.web(realmD, "cl-d", "admin")
	ded := e.newClient(admin, "Dedicated", realmD)
	local := e.newClient(admin, "Local", "")

	derived := e.newSite(d, map[string]any{"name": "derived"})
	if derived.str("client_org_id") != ded || e.siteClient(derived.str("id")) != ded {
		t.Fatalf("site of a dedicated realm = %s", derived.raw)
	}
	e.newSite(d, map[string]any{"name": "named own", "client_org_id": ded})
	e.wantCode(e.do("POST", "/api/v1/sites", d, "", map[string]any{"name": "other", "client_org_id": local}),
		403, "vendor_admin_required", "a dedicated admin naming another client")

	if got := e.newSite(admin, map[string]any{"name": "ungrouped"}).str("client_org_id"); got != "" {
		t.Fatalf("a vendor site got client %s on its own", got)
	}
	if got := e.newSite(admin, map[string]any{"name": "grouped", "client_org_id": local}).str("client_org_id"); got != local {
		t.Fatalf("vendor admin's choice not stored: %q", got)
	}
	if got := e.newSite(admin, map[string]any{"name": "in its realm", "client_org_id": ded}).str("keycloak_realm"); got != realmD {
		t.Fatalf("a dedicated client's site is in %q", got)
	}
	e.wantCode(e.do("POST", "/api/v1/sites", admin, "", map[string]any{
		"name": "nobody", "client_org_id": "11111111-1111-1111-1111-111111111111"}), 400, "unknown_client", "unknown client")
	limited := e.webSites(realmV, "cl-lim", []string{derived.str("id")}, "admin")
	if got := e.newSite(limited, map[string]any{"name": "by a limited admin"}).str("client_org_id"); got != "" {
		t.Fatalf("limited admin's site got client %s", got)
	}
}

func TestASiteWithRecordsKeepsItsClient(t *testing.T) {
	e := clientsEnv(t)
	ctx := context.Background()
	admin := e.web(realmV, "cl-admin", "admin")
	a := e.newClient(admin, "A", "")
	b := e.newClient(admin, "B", "")
	ded := e.newClient(admin, "Dedicated", realmD)

	empty := e.newSite(admin, map[string]any{"name": "empty"}).str("id")
	e.expect(e.setClient(admin, empty, a), 200, "assign")
	e.expect(e.setClient(admin, empty, b), 200, "reassign an unused site")
	e.expect(e.setClient(admin, empty, nil), 200, "clear an unused site")
	e.wantCode(e.do("PUT", "/api/v1/sites/"+empty+"/client", admin, "", map[string]any{}),
		400, "client_org_id_required", "a body without the field must not clear")
	e.wantCode(e.setClient(admin, empty, ded), 409, "client_realm_mismatch", "dedicated client on a vendor site")
	e.wantCode(e.setClient(admin, empty, "11111111-1111-1111-1111-111111111111"), 400, "unknown_client", "unknown")
	e.wantCode(e.setClient(admin, empty, "nope"), 400, "unknown_client", "not a UUID")

	// A site with nothing but a visitor log: grouping it is fine, moving is not.
	used := e.newSite(admin, map[string]any{"name": "used", "client_id": "old text"}).str("id")
	var guardSite, guard string
	guardSite = e.newSite(admin, map[string]any{"name": "guard home"}).str("id")
	if err := e.pool.QueryRow(ctx, `INSERT INTO guards (name, role, site_id) VALUES ('G', 'guard', $1) RETURNING id`, guardSite).Scan(&guard); err != nil {
		t.Fatal(err)
	}
	ownerExec(t, e.pool, `INSERT INTO visitor_logs (site_id, guard_id, visitor_name) VALUES ('`+used+`', '`+guard+`', 'v')`)
	e.expect(e.setClient(admin, used, a), 200, "group a used, ungrouped site")
	e.expect(e.setClient(admin, used, a), 200, "the same client again")
	e.wantCode(e.setClient(admin, used, nil), 409, "site_client_locked", "A to none")
	e.wantCode(e.setClient(admin, used, b), 409, "site_client_locked", "A to B")

	// The ordinary site form does not carry the client and must not clear it.
	e.expect(e.do("PUT", "/api/v1/sites/"+used, admin, "", map[string]any{"name": "used, renamed", "client_org_id": b}), 200, "update")
	if got := e.siteClient(used); got != a {
		t.Fatalf("client of the used site = %q, want %q", got, a)
	}

	// Any table with a site_id counts, also one added after this code.
	fresh := e.newSite(admin, map[string]any{"name": "fresh"}).str("id")
	e.expect(e.setClient(admin, fresh, a), 200, "assign")
	ownerExec(t, e.pool, `CREATE TABLE zz_later_feature (site_id UUID)`)
	t.Cleanup(func() { ownerExec(t, e.pool, `DROP TABLE IF EXISTS zz_later_feature`) })
	ownerExec(t, e.pool, `INSERT INTO zz_later_feature VALUES ('`+fresh+`')`)
	e.wantCode(e.setClient(admin, fresh, b), 409, "site_client_locked", "a table added later")
}

// Stored data that breaks the rules (VENDOR_REALM or KEYCLOAK_REALMS changed
// later) is logged and counted; it never stops the API, which would stop SOS.
func TestBrokenTenancyDataIsLoggedNotFatal(t *testing.T) {
	e := clientsEnv(t)
	ctx := context.Background()
	admin := e.web(realmV, "cl-admin", "admin")
	check := func(vendor string, realms []string) (int, string) {
		t.Helper()
		var out bytes.Buffer
		cfg := &config.Config{VendorRealm: vendor, KeycloakRealms: realms}
		n := jobs.CheckTenancy(ctx, e.pool, cfg, zerolog.New(&out))
		var m dto.Metric
		if err := metrics.TenancyErrors.Write(&m); err != nil {
			t.Fatal(err)
		}
		if got := m.GetGauge().GetValue(); got != float64(n) {
			t.Fatalf("sp_tenancy_errors = %v, want %d", got, n)
		}
		return n, out.String()
	}
	all := []string{realmV, realmD, realm1}
	local := e.newClient(admin, "Local", "")
	e.newClient(admin, "Dedicated", realmD)
	e.newSite(admin, map[string]any{"name": "fine", "client_org_id": local})
	if n, logs := check(realmV, all); n != 0 {
		t.Fatalf("healthy data: %d %s", n, logs)
	}

	for _, c := range []struct {
		name, vendor string
		realms       []string
		want         string
	}{
		{"vendor realm moved", realm1, all, "site "},
		{"vendor realm turned off", "", all, "VENDOR_REALM is empty"},
		{"home realm no longer listed", realmV, []string{realmV, realm1}, "not in KEYCLOAK_REALMS"},
		{"vendor realm is a client's own", realmD, all, "client companies are off"},
	} {
		n, logs := check(c.vendor, c.realms)
		if n == 0 || !strings.Contains(logs, c.want) || !strings.Contains(logs, `"level":"error"`) {
			t.Fatalf("%s: %d %s", c.name, n, logs)
		}
	}

	// An offboarded client whose realm is gone is not an error, and the API runs.
	ownerExec(t, e.pool, `UPDATE client_orgs SET active = false WHERE home_realm = '`+realmD+`'`)
	if n, logs := check(realmV, []string{realmV, realm1}); n != 0 {
		t.Fatalf("offboarded client: %d %s", n, logs)
	}
	without := newEnv(t, func(c *config.Config) { c.VendorRealm = realmV; c.KeycloakRealms = []string{realmV, realm1} })
	without.expect(without.do("GET", "/api/v1/clients", without.web(realmV, "cl-admin", "admin"), "", nil), 200, "API without the offboarded realm")
}
