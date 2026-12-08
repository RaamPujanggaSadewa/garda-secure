package model

import "testing"

func TestScope(t *testing.T) {
	const a, b = "aaaaaaaa-0000-0000-0000-000000000001", "bbbbbbbb-0000-0000-0000-000000000002"
	realm, otherRealm := "r1", "r2"
	whole := Scope{Realm: realm}
	limited := Scope{Realm: realm, Limited: true, Sites: []string{a}}
	nothing := Scope{Realm: realm, Limited: true}

	for _, c := range []struct {
		name  string
		got   bool
		allow bool
	}{
		{"realm: own site", whole.AllowsSite(&Site{ID: a, KeycloakRealm: &realm}), true},
		{"realm: other realm's site", whole.AllowsSite(&Site{ID: a, KeycloakRealm: &otherRealm}), false},
		{"realm: site without a realm", whole.AllowsSite(&Site{ID: a}), false},
		{"limited: listed site", limited.AllowsSite(&Site{ID: a, KeycloakRealm: &realm}), true},
		{"limited: unlisted site", limited.AllowsSite(&Site{ID: b, KeycloakRealm: &realm}), false},
		{"limited: listed ID in another realm", limited.AllowsSite(&Site{ID: a, KeycloakRealm: &otherRealm}), false},
		{"limited: upper-case ID", limited.AllowsSiteID("AAAAAAAA-0000-0000-0000-000000000001"), true},
		{"no site listed", nothing.AllowsSite(&Site{ID: a, KeycloakRealm: &realm}), false},
		{"tablet at an own site", limited.AllowsDevice(&Device{KeycloakRealm: realm, SiteID: new(a)}), true},
		{"tablet at an unlisted site", limited.AllowsDevice(&Device{KeycloakRealm: realm, SiteID: new(b)}), false},
		{"unassigned tablet", limited.AllowsDevice(&Device{KeycloakRealm: realm}), true},
		{"unassigned tablet of another realm", limited.AllowsDevice(&Device{KeycloakRealm: otherRealm}), false},
		{"other realm's tablet", whole.AllowsDevice(&Device{KeycloakRealm: otherRealm, SiteID: new(a)}), false},
	} {
		if c.got != c.allow {
			t.Errorf("%s: allowed = %v, want %v", c.name, c.got, c.allow)
		}
	}
}
