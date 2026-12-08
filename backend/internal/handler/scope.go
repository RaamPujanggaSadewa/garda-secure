package handler

import (
	"github.com/gofiber/fiber/v2"

	"github.com/securepatrol/backend/internal/middleware"
	"github.com/securepatrol/backend/internal/model"
	"github.com/securepatrol/backend/internal/repository"
)

// scopeOf is what the web caller may see; without a principal, nothing.
func scopeOf(c *fiber.Ctx) model.Scope {
	if p := middleware.GetPrincipal(c); p != nil {
		return p.Scope()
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
