package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// ScorecardTargets are the agreed levels of a client (TAQ-28). nil = not set.
type ScorecardTargets struct {
	PatrolCompletionPct   *float64 `json:"patrol_completion_pct"`
	ScheduleCompliancePct *float64 `json:"schedule_compliance_pct"`
	AttendancePct         *float64 `json:"attendance_pct"`
	OnTimePct             *float64 `json:"on_time_pct"`
	SOSResponseMinutes    *float64 `json:"sos_response_minutes"` // upper limit
}

// Targets belong to the client company of a site, or to the site's realm when
// it has none. clientID and realm are that of one site the caller may see.
func targetsOwner(clientID *string, realm string) (column, value string) {
	if clientID != nil {
		return "client_org_id", *clientID
	}
	return "keycloak_realm", realm
}

// ScorecardTargetsFor returns the targets, all nil when none were ever set.
func ScorecardTargetsFor(ctx context.Context, db DBTX, clientID *string, realm string) (ScorecardTargets, error) {
	column, value := targetsOwner(clientID, realm)
	var t ScorecardTargets
	err := db.QueryRow(ctx, `SELECT patrol_completion_pct, schedule_compliance_pct, attendance_pct, on_time_pct, sos_response_minutes
		FROM sla_targets WHERE `+column+` = $1`, value).
		Scan(&t.PatrolCompletionPct, &t.ScheduleCompliancePct, &t.AttendancePct, &t.OnTimePct, &t.SOSResponseMinutes)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return t, fmt.Errorf("ScorecardTargetsFor: %w", err)
	}
	return t, nil
}

// SetScorecardTargets replaces the targets.
func SetScorecardTargets(ctx context.Context, db DBTX, clientID *string, realm string, t ScorecardTargets, actor string) error {
	column, value := targetsOwner(clientID, realm)
	_, err := db.Exec(ctx, `INSERT INTO sla_targets (`+column+`, patrol_completion_pct, schedule_compliance_pct,
		    attendance_pct, on_time_pct, sos_response_minutes, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (`+column+`) DO UPDATE SET patrol_completion_pct = EXCLUDED.patrol_completion_pct,
		    schedule_compliance_pct = EXCLUDED.schedule_compliance_pct, attendance_pct = EXCLUDED.attendance_pct,
		    on_time_pct = EXCLUDED.on_time_pct, sos_response_minutes = EXCLUDED.sos_response_minutes,
		    updated_by = EXCLUDED.updated_by, updated_at = now()`,
		value, t.PatrolCompletionPct, t.ScheduleCompliancePct, t.AttendancePct, t.OnTimePct, t.SOSResponseMinutes, actor)
	if err != nil {
		return fmt.Errorf("SetScorecardTargets: %w", err)
	}
	return nil
}

// ResponseCounts are a site's missed checkpoint time limits (sessions started
// in [from, to)) and its SOS alerts received in [from, to).
type ResponseCounts struct {
	SLABreaches int
	SOS         int
	// SOSMinutes is, per acknowledged alert, the time from the server
	// receiving it to its verified acknowledgement.
	SOSMinutes []float64
}

// SiteResponseCounts reads them.
func SiteResponseCounts(ctx context.Context, db DBTX, siteID string, from, to time.Time) (ResponseCounts, error) {
	var c ResponseCounts
	err := db.QueryRow(ctx, `
		SELECT (SELECT COUNT(*) FROM sla_breaches b JOIN patrol_sessions ps ON ps.id = b.session_id
		         WHERE ps.site_id = $1 AND ps.started_at >= $2 AND ps.started_at < $3),
		       COUNT(*),
		       COALESCE(array_agg((GREATEST(0, EXTRACT(EPOCH FROM (acknowledged_at - received_at))) / 60)::float8)
		                FILTER (WHERE acknowledged_at IS NOT NULL), '{}')
		FROM sos_alerts WHERE site_id = $1 AND received_at >= $2 AND received_at < $3`, siteID, from, to).
		Scan(&c.SLABreaches, &c.SOS, &c.SOSMinutes)
	if err != nil {
		return c, fmt.Errorf("SiteResponseCounts: %w", err)
	}
	return c, nil
}
