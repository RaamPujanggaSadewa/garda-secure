package handler

import (
	"context"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/securepatrol/backend/internal/chainproof"
	"github.com/securepatrol/backend/internal/model"
	"github.com/securepatrol/backend/internal/proofpack"
	"github.com/securepatrol/backend/internal/repository"
	"github.com/securepatrol/backend/internal/service"
)

// packLang is ?lang= (en or id); the site's notification language when absent.
func packLang(c *fiber.Ctx, def string) (string, error) {
	switch l := c.Query("lang"); l {
	case "":
		if def == "en" {
			return "en", nil
		}
		return "id", nil
	case "en", "id":
		return l, nil
	}
	return "", service.BadRequest("invalid_lang", "lang must be en or id")
}

// GET /sites/:id/proof-pack?month=YYYY-MM&lang=en|id[&stored=true]
// The signed monthly proof pack (TAQ-20, D-074): a PDF with the month's
// summaries, the chain head, the newest signed head and the signer's key
// fingerprint, and on its last page the steps to check it with garda-verify.
// Same roles as the chain export (admin, supervisor). It is made now from the
// database; stored=true returns the copy the scheduled job kept instead
// (404 proof_pack_not_kept when there is none). X-Proofpack-Status says
// signed, unsigned_tail, failed, not_proven or no_activity.
// X-Proofpack-Unpinned-Keys is set, beside any status, when the keyring has a new
// signing key (TAQ-64, D-087).
func (h *Handler) proofPack(c *fiber.Ctx) error {
	site, err := h.siteFor(c, c.Params("id"))
	if err != nil {
		return h.fail(c, err)
	}
	month := c.Query("month")
	if month == "" {
		return h.fail(c, service.BadRequest("invalid_month", "month is required (YYYY-MM)"))
	}
	from, to, err := service.MonthRange(month, site.Location())
	if err != nil {
		return h.fail(c, err)
	}
	if !from.Before(service.Now()) {
		return h.fail(c, service.BadRequest("month_in_future", "that month has not started yet"))
	}
	lang, err := packLang(c, site.Config().Language)
	if err != nil {
		return h.fail(c, err)
	}
	if c.Query("stored") == "true" {
		return h.storedPack(c, site, from, to, month, lang)
	}

	// The chain and the figures are read inside one slot and one snapshot, under the export's limits.
	release, err := h.chainGate(c, "export", exportSlots, ChainLimits.PerUserPerMinute)
	if err != nil {
		return h.fail(c, err)
	}
	defer release()
	// A fresh signed head first, outside the snapshot (as the bundle export does).
	signed := h.signNow(c.Context(), site.ID)
	tx, err := h.chainSnapshot(c, ChainLimits.ExportTimeout)
	if err != nil {
		return h.fail(c, err)
	}
	defer func() { _ = tx.Rollback(c.Context()) }()
	now := time.Now()
	fail := func(err error) error {
		err = exportErr(err)
		h.auditFailure(c, site, repository.ExportProofPack, from, to, err)
		return h.fail(c, err)
	}
	// The statement timeout bounds each statement; this bounds the whole read (the bundle and
	// the figures together), then the snapshot is released before the PDF is rendered.
	rctx, cancel := context.WithTimeout(c.Context(), packReadDeadline(ChainLimits.ExportTimeout))
	defer cancel()
	b, err := chainproof.Export(rctx, tx, site.ID, site.Timezone, from, to, now, ChainLimits.ExportMaxEntries)
	if err != nil {
		return fail(err)
	}
	b.NoteSigning(signed)
	data, err := proofpack.Collect(rctx, tx, site, month, b, now)
	if err != nil {
		return fail(err)
	}
	_ = tx.Rollback(c.Context())
	pdf, err := proofpack.Compose(data, lang).Render(now.In(site.Location()))
	if err != nil {
		return fail(err)
	}
	if err := h.auditExport(c, site, repository.ExportProofPack, from, to, int64(len(pdf)), repository.ExportOK, signed.Status, "status "+string(data.Chain.Status)); err != nil {
		return h.fail(c, err)
	}
	// An unsigned pack made now is an open copy too: it never downloads under the final's name.
	return sendPack(c, pdf, string(data.Chain.Status), data.Chain.UnpinnedList(), packDisposition(site.ID, month, lang, data.Chain.Status == proofpack.StatusSigned))
}

// storedPack returns the copy the scheduler kept, with the status it was kept with: the final
// (signed) copy, else the open one. Reads take the user's turn and a slot like the other chain reads.
func (h *Handler) storedPack(c *fiber.Ctx, site *model.Site, from, to time.Time, month, lang string) error {
	siteID := site.ID
	release, err := h.chainGate(c, "stored", storedSlots, ChainLimits.PerUserPerMinute)
	if err != nil {
		return h.fail(c, err)
	}
	defer release()
	for _, key := range []string{proofpack.KeyFinal(siteID, month), proofpack.KeyOpen(siteID, month)} {
		data, status, unpinned, ok, err := h.Storage.GetPack(c.Context(), h.Cfg.MinioBucketBackups, key, 32<<20)
		if err != nil {
			return h.fail(c, err)
		}
		if !ok {
			continue
		}
		if status == "" || (status == "signed" && key != proofpack.KeyFinal(siteID, month)) {
			status = "not_proven" // never claim more than was recorded
		}
		if err := h.auditExport(c, site, repository.ExportProofPack, from, to, int64(len(data)), repository.ExportOK, "stored", "status "+status); err != nil {
			return h.fail(c, err)
		}
		// The copy kept before the month was proven carries ".open" in its name, so it is never
		// mistaken for the final signed copy (or for a pack made now) once it is saved.
		return sendPack(c, data, status, unpinned, packDisposition(siteID, month, lang, status == "signed"))
	}
	return h.fail(c, &service.Error{Status: fiber.StatusNotFound, Code: "proof_pack_not_kept", Msg: "no proof pack was kept for that month"})
}

// packReadDeadline bounds the whole read of a pack (bundle and figures, two reads that each
// may use the statement timeout): twice the statement timeout, as the job allows 5 min for 2.
func packReadDeadline(statement time.Duration) time.Duration { return 2 * statement }

// packDisposition is the download name of a proof pack: proof-pack-<site>-<month>-<lang>.pdf, and
// ...-<lang>.open.pdf for a kept copy that is not the final signed one.
func packDisposition(siteID, month, lang string, final bool) string {
	suffix := ".pdf"
	if !final {
		suffix = ".open.pdf"
	}
	return fmt.Sprintf(`attachment; filename="proof-pack-%s-%s-%s%s"`, siteID[:8], month, lang, suffix)
}

// storedSlots bounds the stored-pack reads (up to 32 MB each) at the same time.
var storedSlots = make(chan struct{}, 2)

func sendPack(c *fiber.Ctx, pdf []byte, status, unpinned, disposition string) error {
	c.Set(fiber.HeaderContentType, "application/pdf")
	c.Set(fiber.HeaderContentDisposition, disposition)
	c.Set(fiber.HeaderCacheControl, "no-store")
	c.Set("X-Proofpack-Status", status)
	if unpinned != "" {
		c.Set("X-Proofpack-Unpinned-Keys", unpinned)
	}
	return c.Send(pdf)
}
