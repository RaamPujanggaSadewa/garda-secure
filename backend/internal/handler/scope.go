package handler

import (
	"context"
	"slices"

	"github.com/gofiber/fiber/v2"

	"github.com/securepatrol/backend/internal/middleware"
	"github.com/securepatrol/backend/internal/model"
	"github.com/securepatrol/backend/internal/repository"
)

const accessKey = "access"

// scopeOf is what the web caller may see; without a resolved access, nothing.
func scopeOf(c *fiber.Ctx) model.Scope {
	if a, ok := c.Locals(accessKey).(access); ok {
		return a.scope
	}
	return model.Scope{Limited: true}
}

// visibleSites returns the sites in the caller's scope (F4, D-035).
func (h *Handler) visibleSites(c *fiber.Ctx, includeInactive bool) ([]model.Site, error) {
	return repository.ListSites(c.Context(), h.DB, scopeOf(c), includeInactive)
}

// visibleSiteIDs is visibleSites as IDs.
func (h *Handler) visibleSiteIDs(c *fiber.Ctx) ([]string, error) {
	sites, err := h.visibleSites(c, false)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(sites))
	for i, s := range sites {
		ids[i] = s.ID
	}
	return ids, nil
}

// access is what the access table of TAQ-25 (design section 2) gives a web
// user: the sites of their requests, and the push audience snapshot.
type access struct {
	scope model.Scope
	push  model.PushUser
}

// accessOf applies the table to a principal. Only staff of the vendor realm,
// users who are not staff and those with a client_org claim cost a query. The first matching row wins and a
// "sites" claim with site IDs only narrows.
func (h *Handler) accessOf(ctx context.Context, p *middleware.Principal) (access, error) {
	a := access{scope: p.Scope(), push: pushUserOf(p)}
	var err error
	switch {
	case p.HasRole(middleware.RoleDevice): // a tablet has its one site (siteFor)
	case p.HasClientOrg:
		err = h.clientAccess(ctx, p, &a)
	case p.HasRole(middleware.RoleAdmin, middleware.RoleSupervisor, middleware.RoleHR):
		if p.Realm == h.Cfg.VendorRealm {
			var vendor string
			vendor, err = repository.VendorRealm(ctx, h.DB, h.Cfg.VendorRealm)
			a.scope.AllRealms = vendor != ""
		}
	default:
		err = h.readerAccess(ctx, p, &a)
	}
	return a, err
}

// clientAccess: the client's sites in the caller's realm, only when the claim
// is exactly one active client and "sites" is exactly by-client or site IDs.
func (h *Handler) clientAccess(ctx context.Context, p *middleware.Principal, a *access) error {
	a.scope = model.Scope{Realm: p.Realm, Limited: true, Sites: []string{}}
	a.push.Sites = []string{}
	if p.ClientOrg == "" {
		return nil
	}
	a.push.ClientOrgID = &p.ClientOrg
	if !p.SitesExact {
		return nil
	}
	ids, belongs, err := repository.ClientSiteIDs(ctx, h.DB, p.ClientOrg, p.Realm, h.Cfg.VendorRealm)
	if err != nil {
		return err
	}
	if !p.SitesByClient {
		ids = slices.DeleteFunc(ids, func(id string) bool { return !slices.Contains(p.Sites, id) })
		a.push.Sites = ids
	}
	a.scope.Sites = ids
	// True also before the client has a site: sending checks the site's client.
	a.push.AllClientSites = p.SitesByClient && belongs
	return nil
}

// readerAccess is a web user who is not staff and has no client_org claim: in
// the vendor realm only the listed sites; elsewhere the realm's sites without a
// client or of its own client, and nothing while that client is inactive.
func (h *Handler) readerAccess(ctx context.Context, p *middleware.Principal, a *access) error {
	vendor, err := repository.VendorRealm(ctx, h.DB, h.Cfg.VendorRealm)
	if err != nil {
		return err
	}
	if p.Realm == vendor {
		a.scope.Limited = true
		if a.scope.Sites == nil {
			a.scope.Sites = []string{}
		}
		a.push.Sites = append([]string{}, a.scope.Sites...)
		return nil
	}
	ids, filtered, closed, err := repository.RealmReaderSites(ctx, h.DB, p.Realm)
	if err != nil || !filtered && !closed {
		return err
	}
	if closed {
		ids = []string{}
	} else if p.SitesRestricted {
		ids = slices.DeleteFunc(ids, func(id string) bool { return !slices.Contains(p.Sites, id) })
	}
	a.scope = model.Scope{Realm: p.Realm, Limited: true, Sites: ids}
	if len(ids) == 0 {
		a.push.Sites = []string{}
	}
	return nil
}

// resolveAccess stores the caller's access for the request. It fails the
// request when it cannot be read: access never defaults to the whole realm.
func (h *Handler) resolveAccess() fiber.Handler {
	return func(c *fiber.Ctx) error {
		if p := middleware.GetPrincipal(c); p != nil {
			a, err := h.accessOf(c.Context(), p)
			if err != nil {
				return h.fail(c, err)
			}
			c.Locals(accessKey, a)
		}
		return c.Next()
	}
}
