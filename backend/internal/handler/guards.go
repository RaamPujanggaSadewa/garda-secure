package handler

import (
	"slices"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	"github.com/securepatrol/backend/internal/middleware"
	"github.com/securepatrol/backend/internal/model"
	"github.com/securepatrol/backend/internal/repository"
	"github.com/securepatrol/backend/internal/service"
)

// A guard works at a home site and, since TAQ-30, at extra sites that may be
// another client's. Staff who see any of those sites see the guard, narrowed
// to what is theirs; only who sees the home site manages them.

// maxGuardSites bounds one placement request.
const maxGuardSites = 100

// siteView is the set of site IDs in the caller's scope, deactivated included.
func (h *Handler) siteView(c *fiber.Ctx) (map[string]bool, error) {
	sites, err := h.visibleSites(c, true)
	if err != nil {
		return nil, err
	}
	view := make(map[string]bool, len(sites))
	for _, s := range sites {
		view[s.ID] = true
	}
	return view, nil
}

// narrowGuard removes what is outside the view and reports whether anything of
// the guard is left to show. The PIN lock comes from activity at any site, so
// it stays with the home site.
func narrowGuard(g *model.Guard, view map[string]bool) bool {
	g.SiteIDs = slices.DeleteFunc(g.SiteIDs, func(id string) bool { return !view[id] })
	if g.SiteID == nil || !view[*g.SiteID] {
		g.SiteID, g.PinLockedUntil = nil, nil
	}
	return len(g.SiteIDs) > 0
}

func (h *Handler) sendGuard(c *fiber.Ctx, g *model.Guard) error {
	view, err := h.siteView(c)
	if err != nil {
		return h.fail(c, err)
	}
	if !narrowGuard(g, view) {
		return h.fail(c, repository.ErrNotFound)
	}
	return c.JSON(g)
}

// guardFor loads a guard the caller manages: the home site is in its scope.
func (h *Handler) guardFor(c *fiber.Ctx, id string) (*model.Guard, error) {
	g, err := repository.GetGuard(c.Context(), h.DB, id)
	if err != nil {
		return nil, err
	}
	view, err := h.siteView(c)
	if err != nil {
		return nil, err
	}
	switch {
	case g.SiteID != nil && view[*g.SiteID]:
		return g, nil
	case slices.ContainsFunc(g.SiteIDs, func(id string) bool { return view[id] }):
		return nil, service.Forbidden("guard_managed_elsewhere", "this guard is managed at another location")
	}
	return nil, repository.ErrNotFound
}

func (h *Handler) listGuards(c *fiber.Ctx) error {
	var guards []model.Guard
	var err error
	if siteID := c.Query("site_id"); siteID != "" {
		site, serr := h.siteFor(c, siteID)
		if serr != nil {
			return h.fail(c, serr)
		}
		guards, err = repository.ListGuardsBySite(c.Context(), h.DB, site.ID)
	} else {
		guards, err = repository.ListGuards(c.Context(), h.DB, scopeOf(c))
	}
	if err != nil {
		return h.fail(c, err)
	}
	view, err := h.siteView(c)
	if err != nil {
		return h.fail(c, err)
	}
	for i := range guards {
		narrowGuard(&guards[i], view)
	}
	return c.JSON(guards)
}

func (h *Handler) getGuard(c *fiber.Ctx) error {
	g, err := repository.GetGuard(c.Context(), h.DB, c.Params("id"))
	if err != nil {
		return h.fail(c, err)
	}
	return h.sendGuard(c, g)
}

// syncSites tells the tablets of these sites that their roster changed.
func syncSites(c *fiber.Ctx, siteIDs []string) {
	for _, id := range siteIDs {
		markSync(c, &id)
	}
}

// PUT /guards/:id/sites {"site_ids": [...]} sets the extra sites of a guard
// within the caller's scope. The home site is implied and ignored if listed.
func (h *Handler) putGuardSites(c *fiber.Ctx) error {
	g, err := h.guardFor(c, c.Params("id"))
	if err != nil {
		return h.fail(c, err)
	}
	middleware.SetAuditBefore(c, g)
	var b struct {
		SiteIDs []string `json:"site_ids"`
	}
	if err := parse(c, &b); err != nil {
		return h.fail(c, err)
	}
	if b.SiteIDs == nil {
		return h.fail(c, service.BadRequest("site_ids_required", "site_ids is required (may be empty)"))
	}
	if len(b.SiteIDs) > maxGuardSites {
		return h.fail(c, service.BadRequest("too_many_sites", "at most %d locations", maxGuardSites))
	}
	var sites []*model.Site
	extra := []string{}
	for _, id := range b.SiteIDs {
		site, err := h.siteFor(c, strings.ToLower(id))
		if err != nil {
			return h.fail(c, err)
		}
		sites = append(sites, site)
		extra = append(extra, site.ID)
	}
	view, err := h.siteView(c)
	if err != nil {
		return h.fail(c, err)
	}
	inView := make([]string, 0, len(view))
	for id := range view {
		inView = append(inView, id)
	}

	ctx := c.Context()
	var before, out *model.Guard
	err = pgx.BeginFunc(ctx, h.DB, func(tx pgx.Tx) error {
		var err error
		if before, err = repository.LockGuard(ctx, tx, g.ID, true); err != nil {
			return err
		}
		// A new placement needs a location that is open for planning.
		for _, s := range sites {
			if before.WorksAt(s.ID) {
				continue
			}
			if !s.Active {
				return service.Conflict("site_inactive", "this location is deactivated; activate it first")
			}
			if err := siteClientOpen(ctx, tx, s.ID); err != nil {
				return err
			}
		}
		if err := repository.SetGuardSites(ctx, tx, g.ID, extra, inView); err != nil {
			return err
		}
		if err := repository.CloseRoster(ctx, tx, g.ID, service.Now()); err != nil {
			return err
		}
		out, err = repository.GetGuard(ctx, tx, g.ID)
		return err
	})
	if err != nil {
		return h.fail(c, err)
	}
	syncSites(c, append(before.SiteIDs, out.SiteIDs...))
	return h.sendGuard(c, out)
}
