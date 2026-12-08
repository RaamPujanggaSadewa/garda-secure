package handler

import (
	"context"
	"slices"
	"strings"
	"time"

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

// placements is a checked request to set a guard's extra sites.
type placements struct {
	sites       []*model.Site
	extra, view []string
}

// placementsFor checks that every requested site is in the caller's scope.
func (h *Handler) placementsFor(c *fiber.Ctx, ids []string) (*placements, error) {
	if len(ids) > maxGuardSites {
		return nil, service.BadRequest("too_many_sites", "at most %d locations", maxGuardSites)
	}
	p := &placements{extra: []string{}, view: []string{}}
	for _, id := range ids {
		site, err := h.siteFor(c, strings.ToLower(id))
		if err != nil {
			return nil, err
		}
		p.sites = append(p.sites, site)
		p.extra = append(p.extra, site.ID)
	}
	view, err := h.siteView(c)
	if err != nil {
		return nil, err
	}
	for id := range view {
		p.view = append(p.view, id)
	}
	return p, nil
}

// apply writes the placements. A new one needs a location open for planning.
func (p *placements) apply(ctx context.Context, tx pgx.Tx, before *model.Guard) error {
	for _, s := range p.sites {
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
	return repository.SetGuardSites(ctx, tx, before.ID, p.extra, p.view)
}

// leaveSites handles the sites the guard no longer works at after a change.
// It refuses while they are on a shift there, remembers the sites for what
// their tablets still send, and closes the roster.
func leaveSites(ctx context.Context, tx pgx.Tx, before, after *model.Guard) error {
	left := slices.DeleteFunc(slices.Clone(before.SiteIDs), after.WorksAt)
	if len(left) == 0 {
		return nil
	}
	for _, id := range left {
		site, err := repository.GetSite(ctx, tx, id)
		if err != nil {
			return err
		}
		window := time.Duration(site.Config().ClockWindowMinutes) * time.Minute
		on, err := repository.OnDuty(ctx, tx, after.ID, id, service.Now(), window)
		if err != nil {
			return err
		}
		if on {
			return service.Conflict("guard_on_duty",
				"this guard is on a shift at a location being removed; remove it after the clock-out or the end of the shift")
		}
	}
	if err := repository.EndPlacements(ctx, tx, after.ID, left); err != nil {
		return err
	}
	return repository.CloseRoster(ctx, tx, after.ID, service.Now())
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
	p, err := h.placementsFor(c, b.SiteIDs)
	if err != nil {
		return h.fail(c, err)
	}

	ctx := c.Context()
	var before, out *model.Guard
	err = pgx.BeginFunc(ctx, h.DB, func(tx pgx.Tx) error {
		var err error
		if before, err = repository.LockGuard(ctx, tx, g.ID, true); err != nil {
			return err
		}
		if err := p.apply(ctx, tx, before); err != nil {
			return err
		}
		if out, err = repository.GetGuard(ctx, tx, g.ID); err != nil {
			return err
		}
		return leaveSites(ctx, tx, before, out)
	})
	if err != nil {
		return h.fail(c, err)
	}
	syncSites(c, append(before.SiteIDs, out.SiteIDs...))
	return h.sendGuard(c, out)
}
