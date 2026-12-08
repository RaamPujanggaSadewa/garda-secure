package model

import (
	"slices"
	"strings"
)

// Scope is what a web caller may see: the sites of its realm, or of every realm
// for vendor staff (AllRealms), narrowed to Sites when Limited (token claim
// "sites", D-042). Handlers decide access with it, never by comparing realms
// themselves (TAQ-25).
type Scope struct {
	Realm     string
	AllRealms bool
	Limited   bool
	Sites     []string // lower-case site IDs; empty and Limited = no site
}

// AllowsSiteID reports whether a site already known to be in a realm of the
// scope is within it.
func (s Scope) AllowsSiteID(id string) bool {
	return !s.Limited || slices.Contains(s.Sites, strings.ToLower(id))
}

// AllowsSite reports whether the caller may access the site.
func (s Scope) AllowsSite(site *Site) bool {
	return site.KeycloakRealm != nil && (s.AllRealms || *site.KeycloakRealm == s.Realm) && s.AllowsSiteID(site.ID)
}

// AllowsDevice reports whether the caller may manage the tablet. Unassigned
// tablets of the own realm are open to limited users too, so they can approve
// them; those of another realm only to unlimited vendor staff.
func (s Scope) AllowsDevice(d *Device) bool {
	own := d.KeycloakRealm == s.Realm
	if d.SiteID == nil {
		return own || s.AllRealms && !s.Limited
	}
	return (own || s.AllRealms) && s.AllowsSiteID(*d.SiteID)
}
