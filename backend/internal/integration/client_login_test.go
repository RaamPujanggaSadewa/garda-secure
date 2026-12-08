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
	"github.com/securepatrol/backend/internal/kcadmin/kcfake"
)

// Client logins (TAQ-25 design PR 5): what a client user may see (owner choice
// B: no employee ID numbers) and how /users creates one (I4, I5).

const secretEmployeeID = "NIK-SECRET-" // every guard's employee ID starts so

func TestClientUsersNeverSeeEmployeeIDs(t *testing.T) {
	s3 := &fakeS3{objs: map[string]fakeObj{}}
	srv := httptest.NewServer(s3)
	defer srv.Close()
	// realm3 is the vendor here, realm4 a client's realm without grouping.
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
	adminV, adminO := e.web(realm3, "eid-admin-v", "admin"), e.web(realm4, "eid-admin-o", "admin")
	own := e.newTenant(realm3, adminV, "eid-own")
	other := e.newTenant(realm4, adminO, "eid-other")
	t.Cleanup(func() {
		if _, err := e.pool.Exec(context.Background(), `DELETE FROM notification_log WHERE status = 'queued' AND site_id = ANY($1)`,
			[]string{own.site, other.site}); err != nil {
			t.Error(err)
		}
	})
	if _, err := e.pool.Exec(context.Background(), `UPDATE guards SET employee_id = $1 || id::text WHERE site_id = ANY($2)`,
		secretEmployeeID, []string{own.site, other.site}); err != nil {
		t.Fatal(err)
	}
	client := e.newClient(adminV, "eid client", "")
	e.expect(e.setClient(adminV, own.site, client), 200, "group")

	// The reads, plus the file formats of the reports.
	paths := []string{}
	for _, c := range scopedRoutes(today, from, to) {
		if method, _, _ := strings.Cut(c.route, " "); method == "GET" && !c.tablet {
			paths = append(paths, c.path)
		}
	}
	for _, p := range slices.Clone(paths) {
		if strings.HasPrefix(p, "/reports/") && !strings.Contains(p, "scorecard") {
			paths = append(paths, p+"&format=csv", p+"&format=xlsx")
		}
	}
	paths = append(paths, "/attendance/daily?site_id={site}&date="+today)

	callers := []struct {
		name, token string
		tenant      *tenant
	}{
		{"bound client user", e.claims(realm3, "eid-bound", bound([]string{client}, []string{"by-client"}), "client-readonly"), own},
		{"listed vendor reader", e.webSites(realm3, "eid-listed", []string{own.site}, "client-readonly"), own},
		{"reader of a client's own realm", e.web(realm4, "eid-reader", "client-readonly"), other},
		{"reader who is also platform admin", e.web(realm4, "eid-plat", "client-readonly", "platform-admin"), other},
	}
	for _, c := range callers {
		answered := 0
		for _, p := range paths {
			r := e.do("GET", "/api/v1"+c.tenant.fill(p), c.token, "", nil)
			if r.status != 200 {
				continue
			}
			answered++
			if bodyHas(r.raw, secretEmployeeID) || bodyHas(r.raw, "Employee ID") || bodyHas(r.raw, "employee_id") {
				t.Errorf("%s: GET %s shows employee IDs: %.300s", c.name, p, r.raw)
			}
		}
		if answered < 20 {
			t.Errorf("%s: only %d reads answered: the test proves too little", c.name, answered)
		}
	}
	// Staff still get them, in every format: the marker is really in those answers.
	for _, role := range []string{"admin", "supervisor", "hr"} {
		tok := e.web(realm3, "eid-"+role, role)
		for _, p := range []string{
			"/attendance/daily?site_id={site}&date=" + today,
			"/reports/attendance/daily?site_id={site}&date=" + today,
			"/reports/attendance/daily?site_id={site}&date=" + today + "&format=csv",
			"/reports/attendance/daily?site_id={site}&date=" + today + "&format=xlsx",
			"/reports/attendance/monthly?site_id={site}&month=" + today[:7],
			"/reports/attendance/monthly?site_id={site}&month=" + today[:7] + "&format=csv",
			"/reports/attendance/monthly?site_id={site}&month=" + today[:7] + "&format=xlsx",
		} {
			r := e.expect(e.do("GET", "/api/v1"+own.fill(p), tok, "", nil), 200, role+" "+p)
			if !bodyHas(r.raw, secretEmployeeID) {
				t.Errorf("%s: %s has no employee ID", role, p)
			}
		}
	}
	// No queued e-mail, WhatsApp or push text carries one.
	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM notification_log
		WHERE strpos(coalesce(subject, '') || coalesce(body, ''), $1) > 0`, secretEmployeeID).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d notifications carry an employee ID (%v)", n, err)
	}
}

// userAdmin is a world with a fake Keycloak behind /users of the vendor realm
// and of the dedicated one.
type userAdmin struct {
	*world
	kc *kcfake.Server
}

func newUserAdmin(t *testing.T) userAdmin {
	t.Helper()
	kc := kcfake.New("securepatrol-admin-api", map[string]string{realmV: "s", realmD: "s"})
	t.Cleanup(kc.Close)
	e := clientsEnv(t, func(c *config.Config) {
		c.KeycloakAdmin = config.KeycloakAdmin{InternalURL: kc.URL, ClientID: "securepatrol-admin-api",
			Secrets: map[string]string{realmV: "s", realmD: "s"}, Timeout: 5 * time.Second}
	})
	return userAdmin{newWorld(e), kc}
}

func (u userAdmin) create(token string, extra map[string]any, roles ...string) resp {
	u.t.Helper()
	body := map[string]any{"username": "u-" + uuid.NewString()[:12], "roles": roles}
	for k, v := range extra {
		body[k] = v
	}
	return u.do("POST", "/api/v1/users", token, "", body)
}

func (u userAdmin) id(r resp) string {
	u.t.Helper()
	u.expect(r, 201, "create user")
	return r.obj()["user"].(map[string]any)["id"].(string)
}

func (u userAdmin) update(token, id string, body map[string]any) resp {
	u.t.Helper()
	return u.do("PUT", "/api/v1/users/"+id, token, "", body)
}

// stored is the Keycloak state of a vendor user: "client_org|sites".
func (u userAdmin) stored(id string) string {
	u.t.Helper()
	k := u.kc.Get(realmV, id)
	return strings.Join(k.Attributes["client_org"], ",") + "|" + strings.Join(k.Attributes["sites"], ",")
}

func (u userAdmin) want(id, state, what string) {
	u.t.Helper()
	if got := u.stored(id); got != state {
		u.t.Errorf("%s: stored %q, want %q", what, got, state)
	}
}

func TestCreatingClientUsers(t *testing.T) {
	u := newUserAdmin(t)
	limited := u.webSites(realmV, "lim-"+u.run, []string{u.a1}, "admin")
	reader := "client-readonly"

	u.wantCode(u.create(u.admin, nil, reader), 400, "client_org_required", "a vendor reader without a client")
	u.wantCode(u.create(u.admin, map[string]any{"sites": []string{u.a1}}, reader), 400, "client_org_required", "with sites only")
	for _, roles := range [][]string{{"supervisor"}, {reader, "hr"}, {reader, "admin"}} {
		u.wantCode(u.create(u.admin, map[string]any{"client_org": u.a}, roles...), 400, "client_org_not_allowed", strings.Join(roles, "+"))
	}
	u.wantCode(u.create(u.admin, map[string]any{"client_org": u.a, "sites": []string{u.b1}}, reader), 400, "client_sites_mismatch", "another client's site")
	u.wantCode(u.create(u.admin, map[string]any{"client_org": u.a, "sites": []string{u.free}}, reader), 400, "client_sites_mismatch", "a site without client")
	u.wantCode(u.create(u.admin, map[string]any{"client_org": u.a, "sites": []string{u.d1}}, reader), 400, "client_sites_mismatch", "another realm's site")
	u.wantCode(u.create(u.admin, map[string]any{"sites": []string{"by-client"}}, reader), 400, "invalid_site", "the word as input")
	u.wantCode(u.create(u.admin, map[string]any{"client_org": uuid.NewString()}, reader), 400, "unknown_client", "unknown")
	u.wantCode(u.create(u.admin, map[string]any{"client_org": u.d}, reader), 409, "client_realm_mismatch", "a client with its own realm")
	u.wantCode(u.create(limited, map[string]any{"client_org": u.a, "sites": []string{u.a1}}, reader), 403, "vendor_admin_required", "limited admin")
	u.wantCode(u.create(u.dedAdmin, map[string]any{"client_org": u.a}, reader), 403, "vendor_admin_required", "another realm's admin")
	u.expect(u.create(u.dedAdmin, nil, reader), 201, "a reader of a dedicated realm needs no client")

	r := u.create(u.admin, map[string]any{"client_org": u.a}, reader)
	all := u.id(r)
	u.want(all, u.a+"|by-client", "all the client's sites")
	view := r.obj()["user"].(map[string]any)
	if view["client_org"] != u.a || len(view["sites"].([]any)) != 0 {
		t.Errorf("view = %v", view)
	}
	// Owner choice I: client users enrol a second factor.
	if got := u.kc.Get(realmV, all).RequiredActions; !slices.Contains(got, "CONFIGURE_TOTP") {
		t.Errorf("required actions = %v", got)
	}
	u.want(u.id(u.create(u.admin, map[string]any{"client_org": u.a, "sites": []string{u.a1}}, reader)), u.a+"|"+u.a1, "narrowed")

	ownerExec(t, u.pool, `UPDATE client_orgs SET active = false WHERE id = '`+u.a+`'`)
	u.wantCode(u.create(u.admin, map[string]any{"client_org": u.a}, reader), 409, "client_inactive", "inactive client")
	ownerExec(t, u.pool, `UPDATE client_orgs SET active = true`)

	// Without a usable vendor realm there are no client users to make.
	off := newEnv(t, func(c *config.Config) {
		c.KeycloakAdmin = config.KeycloakAdmin{InternalURL: u.kc.URL, ClientID: "securepatrol-admin-api",
			Secrets: map[string]string{realmV: "s"}, Timeout: 5 * time.Second}
	})
	ou := u
	w := *u.world
	w.env = off
	ou.world = &w
	admin := off.web(realmV, "off-"+u.run, "admin")
	ou.wantCode(ou.create(admin, map[string]any{"client_org": u.a}, reader), 409, "clients_disabled", "no vendor realm")
	ou.expect(ou.create(admin, nil, reader), 201, "readers as before")
}

func TestChangingClientUsers(t *testing.T) {
	u := newUserAdmin(t)
	reader := "client-readonly"
	roles := []string{reader}

	// A bound account without "sites" (made in the console) sees nothing; an
	// unrelated edit must not widen it.
	bare := u.kc.AddUser(realmV, kcfake.User{Username: "bare-" + u.run, Enabled: true, Roles: []string{reader},
		Attributes: map[string][]string{"client_org": {u.a}}}).ID
	u.wantCode(u.update(u.admin, bare, map[string]any{"first_name": "x"}), 400, "client_sites_mismatch", "edit without sites")
	u.want(bare, u.a+"|", "untouched")
	u.expect(u.update(u.admin, bare, map[string]any{"sites": []string{}}), 200, "all locations chosen")
	u.want(bare, u.a+"|by-client", "chosen")

	// An unbound reader from before: disabling always works, other writes bind.
	old := u.kc.AddUser(realmV, kcfake.User{Username: "old-" + u.run, Enabled: true, Roles: []string{reader}}).ID
	u.expect(u.update(u.admin, old, map[string]any{"enabled": false}), 200, "disable")
	u.wantCode(u.update(u.admin, old, map[string]any{"enabled": true}), 400, "client_org_required", "enable unbound")
	u.wantCode(u.update(u.admin, old, map[string]any{"first_name": "x"}), 400, "client_org_required", "edit unbound")
	u.expect(u.update(u.admin, old, map[string]any{"enabled": true, "client_org": u.a}), 200, "bind")
	u.want(old, u.a+"|by-client", "bound")

	// The current web form sends roles and an empty site list: nothing changes.
	u.expect(u.update(u.admin, old, map[string]any{"first_name": "x", "roles": roles, "sites": []string{}}), 200, "web save")
	u.want(old, u.a+"|by-client", "after a web save")
	u.expect(u.update(u.admin, old, map[string]any{"sites": []string{u.a1}}), 200, "narrow")
	u.want(old, u.a+"|"+u.a1, "narrowed")
	u.expect(u.update(u.admin, old, map[string]any{"first_name": "y"}), 200, "unrelated edit")
	u.want(old, u.a+"|"+u.a1, "kept")
	u.wantCode(u.update(u.admin, old, map[string]any{"client_org": u.b}), 400, "client_sites_mismatch", "rebind keeping A's site")
	u.wantCode(u.update(u.admin, old, map[string]any{"sites": []string{u.b1}}), 400, "client_sites_mismatch", "another client's site")

	limited := u.webSites(realmV, "lim-"+u.run, []string{u.a1}, "admin")
	u.wantCode(u.update(limited, old, map[string]any{"client_org": u.b}), 403, "vendor_admin_required", "limited rebind")
	u.wantCode(u.update(limited, old, map[string]any{"client_org": ""}), 403, "vendor_admin_required", "limited unbind")
	u.wantCode(u.update(limited, old, map[string]any{"sites": []string{}}), 403, "sites_required", "limited widening")
	u.expect(u.update(limited, old, map[string]any{"sites": []string{u.a1}}), 200, "limited edit within their site")

	u.expect(u.update(u.admin, old, map[string]any{"client_org": u.b, "sites": []string{}}), 200, "rebind")
	u.want(old, u.b+"|by-client", "rebound")
	u.wantCode(u.update(u.admin, old, map[string]any{"roles": []string{"supervisor"}}), 400, "client_org_not_allowed", "staff keeping a client")
	u.expect(u.update(u.admin, old, map[string]any{"roles": []string{"supervisor"}, "client_org": ""}), 200, "unbind to staff")
	u.want(old, "|", "unbound staff")
	u.wantCode(u.update(u.admin, old, map[string]any{"roles": roles}), 400, "client_org_required", "back to reader")

	// A deactivated client's users can still be disabled.
	u.expect(u.update(u.admin, old, map[string]any{"roles": roles, "client_org": u.a}), 200, "bind again")
	ownerExec(t, u.pool, `UPDATE client_orgs SET active = false WHERE id = '`+u.a+`'`)
	u.wantCode(u.update(u.admin, old, map[string]any{"first_name": "z"}), 409, "client_inactive", "edit")
	u.expect(u.update(u.admin, old, map[string]any{"enabled": false}), 200, "disable")
	u.want(old, u.a+"|by-client", "kept for a rollback")
}
