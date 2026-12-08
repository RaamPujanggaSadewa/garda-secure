//go:build integration

package integration

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/securepatrol/backend/internal/config"
	"github.com/securepatrol/backend/internal/kcadmin/kcfake"
	"github.com/securepatrol/backend/internal/push"
)

// Push audience of client companies (TAQ-25 design PR 3): who gets a site's
// event, and what the stored snapshot of each kind of user says.

func pushWorld(t *testing.T, opts ...func(*config.Config)) *world {
	t.Helper()
	pub, priv, err := push.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	e := clientsEnv(t, append([]func(*config.Config){func(c *config.Config) {
		c.Push = config.Push{VAPIDPublicKey: pub, VAPIDPrivateKey: priv, Subject: "mailto:ops@garda.test"}
	}}, opts...)...)
	e.push.Web.UseHTTPClient(newFakeWebPush(t).client(), "push.test")
	ownerExec(t, e.pool, `DELETE FROM push_users`) // the audience is per realm, and realms are shared
	t.Cleanup(func() { ownerExec(t, e.pool, `DELETE FROM push_users`) })
	return newWorld(e)
}

// subscribe registers a browser for the token and, for client users, opts into
// incident_high.
func (w *world) subscribe(token string) string {
	w.t.Helper()
	id := w.expect(w.do("POST", "/api/v1/push/subscriptions", token, "",
		subscribeBody("https://push.test/"+uuid.NewString())), 201, "subscribe").str("id")
	w.expect(w.do("PUT", "/api/v1/push/preferences", token, "", map[string]any{"events": map[string]bool{"incident_high": true}}), 200, "opt in")
	return id
}

// snapshotOf is the stored audience: "client|sites|all".
func (w *world) snapshotOf(user string) string {
	w.t.Helper()
	var s string
	if err := w.pool.QueryRow(context.Background(), `
		SELECT coalesce(client_org_id::text, '-') || '|' || coalesce(array_to_string(sites, ','), 'NULL') || '|' || all_client_sites
		FROM push_users WHERE keycloak_user_id = $1`, user).Scan(&s); err != nil {
		w.t.Fatalf("snapshot of %s: %v", user, err)
	}
	return s
}

// raise files a high incident at the site and returns who gets the push.
func (w *world) raise(tablet fieldSite) []string {
	w.t.Helper()
	inc := w.expect(w.do("POST", "/api/v1/incidents", tablet.tablet, tablet.guard,
		map[string]any{"type": "theft", "severity": "high", "description": "x"}), 201, "incident").str("id")
	rows, err := w.pool.Query(context.Background(), `SELECT recipient FROM notification_log
		WHERE channel = 'webpush' AND event_type = 'incident_high' AND body LIKE '%' || $1 || '%'`, inc)
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			w.t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func TestPushStaysInsideTheClient(t *testing.T) {
	w := pushWorld(t)
	e := w.env
	atSite := func(admin, realm, site string) fieldSite {
		fs := e.newFieldSite(realm, admin, "push "+uuid.NewString()[:8])
		if site != "" {
			ownerExec(t, e.pool, `UPDATE sites SET client_org_id = '`+site+`' WHERE id = '`+fs.site+`'`)
		}
		return fs
	}
	sa := atSite(w.admin, realmV, w.a)
	sa2 := atSite(w.admin, realmV, w.a)
	sb := atSite(w.admin, realmV, w.b)
	sd := atSite(w.dedAdmin, realmD, w.d)
	stray := atSite(w.dedAdmin, realmD, w.a) // stored data gone wrong

	names := map[string]string{}
	user := func(name, realm string, extra map[string]any, role string) string {
		id := name + "-" + w.run
		names[w.subscribe(e.claims(realm, id, extra, role))] = name
		return id
	}
	byClient := []string{"by-client"}
	admin := user("admin", realmV, nil, "admin")
	user("supB", realmV, map[string]any{"sites": []string{sb.site}}, "supervisor")
	userA := user("userA", realmV, bound([]string{w.a}, byClient), "client-readonly")
	userA2 := user("userA2", realmV, bound([]string{w.a}, []string{sa2.site, sb.site}), "client-readonly")
	user("userB", realmV, bound([]string{w.b}, byClient), "client-readonly")
	broken := user("broken", realmV, bound([]string{w.a}, []string{"garbage"}), "client-readonly")
	two := user("two", realmV, bound([]string{w.a, w.b}, byClient), "client-readonly")
	foreignIDs := user("foreignIDs", realmV, bound([]string{w.a}, []string{sb.site}), "client-readonly")
	unbound := user("unbound", realmV, nil, "client-readonly")
	user("listed", realmV, map[string]any{"sites": []string{sb.site}}, "client-readonly")
	dr := user("dedReader", realmD, nil, "client-readonly")
	user("dedStaff", realmD, nil, "supervisor")

	for who, want := range map[string]string{
		admin:      "-|NULL|false",
		userA:      w.a + "||true",
		userA2:     w.a + "|" + sa2.site + "|false",
		broken:     w.a + "||false",
		two:        "-||false",
		foreignIDs: w.a + "||false",
		unbound:    "-||false",
		dr:         "-|NULL|false",
	} {
		if got := w.snapshotOf(who); got != want {
			t.Errorf("snapshot of %s = %q, want %q", who, got, want)
		}
	}

	got := func(fs fieldSite) []string {
		out := []string{}
		for _, id := range w.raise(fs) {
			out = append(out, names[id])
		}
		slices.Sort(out)
		return out
	}
	want := func(what string, fs fieldSite, who ...string) {
		t.Helper()
		if g := got(fs); !sameSet(g, who...) {
			t.Errorf("%s: push to %v, want %v", what, g, who)
		}
	}
	want("client A's first site", sa, "admin", "userA")
	want("client A's second site", sa2, "admin", "userA", "userA2")
	want("client B's site", sb, "admin", "supB", "userB", "listed")
	want("the dedicated client's site", sd, "admin", "dedReader", "dedStaff")
	want("another client's site in the dedicated realm", stray, "admin", "dedStaff")

	// A snapshot written before VENDOR_REALM was set has no site list at all.
	ownerExec(t, e.pool, `UPDATE push_users SET sites = NULL WHERE keycloak_user_id = '`+unbound+`'`)
	want("an old snapshot of an unbound vendor reader", sa, "admin", "userA")

	// Changes made behind the snapshot's back are applied when sending.
	ownerExec(t, e.pool, `UPDATE sites SET client_org_id = '`+w.b+`' WHERE id = '`+sa2.site+`'`)
	want("a site moved to B", sa2, "admin", "userB")
	ownerExec(t, e.pool, `UPDATE sites SET client_org_id = '`+w.a+`' WHERE id = '`+sa2.site+`'`,
		`UPDATE client_orgs SET active = false WHERE id IN ('`+w.a+`', '`+w.d+`')`)
	want("client A inactive", sa, "admin")
	want("dedicated client inactive", sd, "admin", "dedStaff")
	ownerExec(t, e.pool, `UPDATE client_orgs SET active = true`)

	// A rebind is written at the user's next request, not after the throttle.
	e.expect(e.do("GET", "/api/v1/me", e.claims(realmV, userA, bound([]string{w.b}, byClient), "client-readonly"), "", nil), 200, "rebound")
	deadline := time.Now().Add(5 * time.Second)
	for w.snapshotOf(userA) != w.b+"||true" {
		if time.Now().After(deadline) {
			t.Fatalf("snapshot after the rebind = %q", w.snapshotOf(userA))
		}
		time.Sleep(20 * time.Millisecond)
	}
	want("A after the rebind", sa, "admin")
}

// An admin's change in the web writes the snapshot by the same rule as a request.
func TestUserAdminChangeWritesTheClientSnapshot(t *testing.T) {
	kc := kcfake.New("securepatrol-admin-api", map[string]string{realmV: "s"})
	t.Cleanup(kc.Close)
	w := pushWorld(t, func(c *config.Config) {
		c.KeycloakAdmin = config.KeycloakAdmin{InternalURL: kc.URL, ClientID: "securepatrol-admin-api",
			Secrets: map[string]string{realmV: "s"}, Timeout: 5 * time.Second}
	})
	e := w.env
	i := 0
	change := func(attrs map[string][]string, role string, status int) string {
		t.Helper()
		i++
		u := kc.AddUser(realmV, kcfake.User{Username: fmt.Sprintf("kc-%d-%s", i, w.run), Enabled: true,
			Roles: []string{role}, Attributes: attrs})
		w.subscribe(e.claims(realmV, u.ID, nil, role))
		e.expect(e.do("PUT", "/api/v1/users/"+u.ID, w.admin, "", map[string]any{"first_name": "x"}), status, "update user")
		return w.snapshotOf(u.ID)
	}
	for _, c := range []struct {
		name, want, role string
		attrs            map[string][]string
	}{
		{"bound by client", w.a + "||true", "client-readonly", map[string][]string{"client_org": {w.a}, "sites": {"by-client"}}},
		{"bound to one site", w.a + "|" + w.a1 + "|false", "client-readonly", map[string][]string{"client_org": {w.a}, "sites": {w.a1}}},
		{"staff", "-|NULL|false", "supervisor", nil},
	} {
		if got := change(c.attrs, c.role, 200); !strings.EqualFold(got, c.want) {
			t.Errorf("%s: snapshot %q, want %q", c.name, got, c.want)
		}
	}
	// Accounts the client rules do not allow cannot be saved here.
	change(map[string][]string{"client_org": {w.a}}, "client-readonly", 400)
	change(map[string][]string{"client_org": {w.a, w.b}, "sites": {"by-client"}}, "client-readonly", 400)
	change(nil, "client-readonly", 400)
}

// A client user may subscribe before the client has any site: they still get the
// pushes of the sites added later, without opening the dashboard again.
func TestPushReachesAClientUsersLaterSites(t *testing.T) {
	w := pushWorld(t)
	client := w.newClient(w.admin, "later "+w.run, "")
	id := "early-" + w.run
	sub := w.subscribe(w.claims(realmV, id, bound([]string{client}, []string{"by-client"}), "client-readonly"))
	if got := w.snapshotOf(id); got != client+"||true" {
		t.Fatalf("snapshot = %q", got)
	}
	fs := w.newFieldSite(realmV, w.admin, "later site "+w.run)
	ownerExec(t, w.pool, `UPDATE sites SET client_org_id = '`+client+`' WHERE id = '`+fs.site+`'`)
	if got := w.raise(fs); !sameSet(got, sub) {
		t.Fatalf("push to %v, want the early subscriber", got)
	}
}

// A claim naming another realm's client is stored as "nothing".
func TestPushSnapshotOfAForeignClaimIsEmpty(t *testing.T) {
	w := pushWorld(t)
	for realm, client := range map[string]string{realmD: w.a, realmV: w.d} {
		id := "foreign-" + realm + w.run
		w.subscribe(w.claims(realm, id, bound([]string{client}, []string{"by-client"}), "client-readonly"))
		if got := w.snapshotOf(id); got != client+"||false" {
			t.Errorf("snapshot in %s = %q", realm, got)
		}
	}
}
