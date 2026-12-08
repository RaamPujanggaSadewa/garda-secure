package handler

import (
	"github.com/gofiber/fiber/v2"

	"github.com/securepatrol/backend/internal/repository"
	"github.com/securepatrol/backend/internal/service"
	"github.com/securepatrol/backend/internal/sysstatus"
)

// GET /system/status — what the install runs and how old its backups are
// (TAQ-37). Operator information: platform-admin only.
func (h *Handler) systemStatus(c *fiber.Ctx) error {
	backup, err := repository.GetBackupSummary(c.Context(), h.DB)
	if err != nil {
		return h.fail(c, err)
	}
	now := service.Now()
	running := sysstatus.Release(h.Cfg.AppVersion)
	// Not c.Context(): the HTTP client may keep it after fasthttp has reused it.
	latest := h.updates.Latest(c.UserContext())

	update := fiber.Map{}
	state, reason := sysstatus.Compare(running, latest.Tag)
	if latest.Reason != "" {
		state, reason = sysstatus.StateUnknown, latest.Reason
	}
	update["state"] = state
	if reason != "" {
		update["reason"] = reason
	}
	if latest.Tag != "" {
		update["latest"] = latest.Tag
	}
	if !latest.CheckedAt.IsZero() {
		update["checked_at"] = latest.CheckedAt.UTC()
	}
	version := fiber.Map{}
	if running != "" {
		version["running"] = running
	}
	backup.State = sysstatus.BackupState(backup.LastSuccessAt, backup.LastRun, now)
	return c.JSON(fiber.Map{
		"version": version,
		"update":  update,
		"backup":  backup,
		"offsite": sysstatus.ReadOffsite(h.Cfg.OffsiteStatusFile, now),
	})
}
