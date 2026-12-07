package handler

import (
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/securepatrol/backend/internal/chainproof"
	"github.com/securepatrol/backend/internal/repository"
)

// Per-record chain check (TAQ-60, D-086). Each route has the roles and the
// site check of the view of its record. No record content is returned.

type recordChainView struct {
	// State is the worst of the record and its amendments.
	State      string                   `json:"state"`
	CheckedAt  time.Time                `json:"checked_at"`
	Record     chainproof.RecordCheck   `json:"record"`
	Amendments []chainproof.RecordCheck `json:"amendments"`
}

// GET /attendance/:id/chain
func (h *Handler) attendanceChain(c *fiber.Ctx) error {
	rec, err := repository.GetAttendance(c.Context(), h.DB, c.Params("id"))
	if err != nil {
		return h.fail(c, err)
	}
	return h.recordChain(c, rec.SiteID, repository.ChainAttendance, rec.ID, nil)
}

// GET /patrol/scans/:id/chain
func (h *Handler) scanChain(c *fiber.Ctx) error {
	id, siteID, err := repository.ScanSite(c.Context(), h.DB, c.Params("id"))
	if err != nil {
		return h.fail(c, err)
	}
	return h.recordChain(c, siteID, repository.ChainScan, id, nil)
}

// GET /incidents/:id/chain
func (h *Handler) incidentChain(c *fiber.Ctx) error {
	inc, err := repository.GetIncident(c.Context(), h.DB, c.Params("id"))
	if err != nil {
		return h.fail(c, err)
	}
	amendments, err := repository.ListAmendments(c.Context(), h.DB, inc.ID)
	if err != nil {
		return h.fail(c, err)
	}
	ids := make([]string, len(amendments))
	for i, a := range amendments {
		ids[i] = a.ID
	}
	return h.recordChain(c, inc.SiteID, repository.ChainIncident, inc.ID, ids)
}

// recordChain checks the caller's access to the site, then the record and its
// amendments in one read-only snapshot.
func (h *Handler) recordChain(c *fiber.Ctx, siteID, kind, id string, amendmentIDs []string) error {
	site, err := h.siteFor(c, siteID)
	if err != nil {
		return h.fail(c, err)
	}
	tx, err := h.chainSnapshot(c, ChainLimits.VerifyTimeout)
	if err != nil {
		return h.fail(c, err)
	}
	defer func() { _ = tx.Rollback(c.Context()) }()
	now := time.Now().UTC()
	view := recordChainView{CheckedAt: now, Amendments: []chainproof.RecordCheck{}}
	if view.Record, err = chainproof.CheckRecord(c.Context(), tx, site.ID, kind, id, now); err != nil {
		return h.fail(c, err)
	}
	for _, a := range amendmentIDs {
		check, err := chainproof.CheckRecord(c.Context(), tx, site.ID, repository.ChainIncidentAmendment, a, now)
		if err != nil {
			return h.fail(c, err)
		}
		view.Amendments = append(view.Amendments, check)
	}
	view.State = chainproof.WorstState(append(view.Amendments, view.Record)...)
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(view)
}
