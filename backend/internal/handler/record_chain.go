package handler

import (
	"context"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/securepatrol/backend/internal/chainproof"
	"github.com/securepatrol/backend/internal/repository"
	"github.com/securepatrol/backend/internal/service"
)

// Per-record chain check (TAQ-60, D-086). Each route has the roles and the
// site check of the view of its record. No record content is returned.

type recordChainView struct {
	// State is the worst of the record and its amendments.
	State string `json:"state"`
	// Trust is "pinned" when the server has key pins configured (CHAIN_KEY_PINS),
	// else "unverified_trust": the keyring in the database vouches for itself.
	Trust      string                   `json:"trust"`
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

// recordChain checks the caller's access to the site, takes the caller's turn,
// then checks the record and its amendments in one read-only snapshot under one
// deadline.
func (h *Handler) recordChain(c *fiber.Ctx, siteID, kind, id string, amendmentIDs []string) error {
	site, err := h.siteFor(c, siteID)
	if err != nil {
		return h.fail(c, err)
	}
	release, err := h.chainGate(c, "record", recordSlots, ChainLimits.RecordPerUserPerMinute)
	if err != nil {
		return h.fail(c, err)
	}
	defer release()
	refs := []chainproof.RecordRef{{Kind: kind, ID: id}}
	for _, a := range amendmentIDs {
		refs = append(refs, chainproof.RecordRef{Kind: repository.ChainIncidentAmendment, ID: a})
	}
	now := time.Now().UTC()
	checks, err := h.checkRecords(c.Context(), site.ID, refs, now)
	if chainproof.IsTimeout(err) {
		err = service.BadRequest("verify_too_large", "the check took too long: export the bundle and check it offline with garda-verify")
	}
	if err != nil {
		return h.fail(c, err)
	}
	view := recordChainView{State: chainproof.WorstState(checks...), Trust: "unverified_trust", CheckedAt: now, Record: checks[0], Amendments: checks[1:]}
	if len(h.Cfg.ChainKeyPins) > 0 {
		view.Trust = "pinned"
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(view)
}

func (h *Handler) checkRecords(parent context.Context, siteID string, refs []chainproof.RecordRef, now time.Time) ([]chainproof.RecordCheck, error) {
	ctx, cancel := context.WithTimeout(parent, ChainLimits.RecordTimeout)
	defer cancel()
	tx, err := h.snapshot(ctx, ChainLimits.RecordTimeout)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(parent) }()
	return chainproof.CheckRecords(ctx, tx, siteID, refs, h.Cfg.ChainKeyPins, now)
}
