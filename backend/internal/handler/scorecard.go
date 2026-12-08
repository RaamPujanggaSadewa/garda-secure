package handler

import (
	"context"

	"github.com/gofiber/fiber/v2"

	"github.com/securepatrol/backend/internal/middleware"
	"github.com/securepatrol/backend/internal/model"
	"github.com/securepatrol/backend/internal/repository"
	"github.com/securepatrol/backend/internal/scorecard"
	"github.com/securepatrol/backend/internal/service"
)

type scorecardPeriods struct {
	Current  scorecard.Metrics `json:"current"`
	Previous scorecard.Metrics `json:"previous"`
}

type scorecardSite struct {
	SiteID   string `json:"site_id"`
	SiteName string `json:"site_name"`
	scorecardPeriods
}

type scorecardClient struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func realmOf(site *model.Site) string {
	if site.KeycloakRealm == nil {
		return ""
	}
	return *site.KeycloakRealm
}

func sameClient(a, b *string) bool { return a == b || a != nil && b != nil && *a == *b }

// GET /reports/scorecard?site_id=&month=YYYY-MM (TAQ-28): the client of the
// site, over those of its sites the caller may see.
func (h *Handler) reportScorecard(c *fiber.Ctx) error {
	site, err := h.siteFor(c, c.Query("site_id"))
	if err != nil {
		return h.fail(c, err)
	}
	month := c.Query("month")
	if month == "" {
		month = service.Now().In(site.Location()).Format("2006-01")
	}
	if _, _, err := service.MonthRange(month, site.Location()); err != nil {
		return h.fail(c, err)
	}
	previous := scorecard.Previous(month)
	ctx := c.Context()
	// Deactivated sites still count for the months they worked.
	visible, err := h.visibleSites(c, true)
	if err != nil {
		return h.fail(c, err)
	}
	var total, totalBefore scorecard.Month
	sites := []scorecardSite{}
	for i := range visible {
		s := &visible[i]
		// Sites without a client are added up per realm, as their targets are.
		if !sameClient(s.ClientOrgID, site.ClientOrgID) || site.ClientOrgID == nil && realmOf(s) != realmOf(site) {
			continue
		}
		cur, prev, err := collectBoth(ctx, h.DB, s, month, previous)
		if err != nil {
			return h.fail(c, err)
		}
		row := scorecardSite{s.ID, s.Name, scorecardPeriods{cur.Metrics(), prev.Metrics()}}
		if !s.Active && row.Current == (scorecard.Metrics{}) && row.Previous == (scorecard.Metrics{}) {
			continue
		}
		total.Add(cur)
		totalBefore.Add(prev)
		sites = append(sites, row)
	}
	var client *scorecardClient
	if site.ClientOrgID != nil {
		org, err := repository.GetClient(ctx, h.DB, *site.ClientOrgID)
		if err != nil {
			return h.fail(c, err)
		}
		client = &scorecardClient{org.ID, org.Name}
	}
	targets, err := repository.ScorecardTargetsFor(ctx, h.DB, site.ClientOrgID, realmOf(site))
	if err != nil {
		return h.fail(c, err)
	}
	return c.JSON(fiber.Map{
		"site_id": site.ID, "month": month, "previous_month": previous, "client": client,
		"targets": targets, "can_edit_targets": canEditTargets(c),
		"total": scorecardPeriods{total.Metrics(), totalBefore.Metrics()}, "sites": sites,
	})
}

func collectBoth(ctx context.Context, db repository.DBTX, site *model.Site, month, previous string) (scorecard.Month, scorecard.Month, error) {
	cur, err := scorecard.Collect(ctx, db, site, month)
	if err != nil {
		return cur, scorecard.Month{}, err
	}
	prev, err := scorecard.Collect(ctx, db, site, previous)
	return cur, prev, err
}

// Targets cover every site of a client, so only an admin who is not limited to
// some sites sets them.
func canEditTargets(c *fiber.Ctx) bool {
	return middleware.GetPrincipal(c).HasRole(middleware.RoleAdmin) && !scopeOf(c).Limited
}

// PUT /reports/scorecard/targets?site_id= replaces the targets of the site's
// client; an omitted or null target is unset.
func (h *Handler) setScorecardTargets(c *fiber.Ctx) error {
	site, err := h.siteFor(c, c.Query("site_id"))
	if err != nil {
		return h.fail(c, err)
	}
	if !canEditTargets(c) {
		return h.fail(c, service.Forbidden("targets_need_all_sites", "only an admin who is not limited to some locations may set targets"))
	}
	var t repository.ScorecardTargets
	if err := parse(c, &t); err != nil {
		return h.fail(c, err)
	}
	for field, v := range map[string]*float64{
		scorecard.PatrolCompletion: t.PatrolCompletionPct, scorecard.ScheduleCompliance: t.ScheduleCompliancePct,
		scorecard.Attendance: t.AttendancePct, scorecard.OnTime: t.OnTimePct,
	} {
		if v != nil && (*v < 0 || *v > 100) {
			return h.fail(c, service.BadRequest("target_out_of_range", "%s must be between 0 and 100", field).WithField(field))
		}
	}
	if v := t.SOSResponseMinutes; v != nil && (*v <= 0 || *v > 1440) {
		return h.fail(c, service.BadRequest("target_out_of_range", "the response time must be above 0 and at most 1440 minutes").WithField(scorecard.SOSResponse))
	}
	before, err := repository.ScorecardTargetsFor(c.Context(), h.DB, site.ClientOrgID, realmOf(site))
	if err != nil {
		return h.fail(c, err)
	}
	middleware.SetAuditBefore(c, before)
	p := middleware.GetPrincipal(c)
	if err := repository.SetScorecardTargets(c.Context(), h.DB, site.ClientOrgID, realmOf(site), t, p.Realm+"/"+p.Username); err != nil {
		return h.fail(c, err)
	}
	return c.JSON(fiber.Map{"site_id": site.ID, "targets": t})
}
