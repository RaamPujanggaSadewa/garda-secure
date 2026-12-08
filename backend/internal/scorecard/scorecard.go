// Package scorecard is the monthly SLA and compliance scorecard of a client's
// sites (TAQ-28), used by the API and the monthly recap e-mail. It holds counts
// only: no guard is named.
package scorecard

import (
	"context"
	"math"
	"slices"
	"time"

	"github.com/securepatrol/backend/internal/model"
	"github.com/securepatrol/backend/internal/repository"
	"github.com/securepatrol/backend/internal/service"
)

// Month is what one site, or several added together, did in a month.
type Month struct {
	PatrolSessions int
	PatrolPctSum   float64 // completion % summed over the sessions
	Patrols        repository.ComplianceCounts
	Present        int // shifts
	Late           int
	Absent         int
	SLABreaches    int
	SOS            int
	SOSMinutes     []float64
}

// Add adds another site's month.
func (m *Month) Add(o Month) {
	m.PatrolSessions += o.PatrolSessions
	m.PatrolPctSum += o.PatrolPctSum
	m.Patrols.Add(o.Patrols)
	m.Present += o.Present
	m.Late += o.Late
	m.Absent += o.Absent
	m.SLABreaches += o.SLABreaches
	m.SOS += o.SOS
	m.SOSMinutes = append(m.SOSMinutes, o.SOSMinutes...)
}

// Metrics are the figures of a Month; nil means there was nothing to measure.
// The definitions are those of the monthly recap, the schedule compliance
// report and the guard KPIs, taken over the whole site.
type Metrics struct {
	PatrolCompletionPct   *float64 `json:"patrol_completion_pct"`   // checkpoints scanned, averaged over sessions
	ScheduleCompliancePct *float64 `json:"schedule_compliance_pct"` // scheduled patrols started on time / decided
	AttendancePct         *float64 `json:"attendance_pct"`          // (present + late) / decided shifts
	OnTimePct             *float64 `json:"on_time_pct"`             // present / (present + late)
	SOSResponseMinutes    *float64 `json:"sos_response_minutes"`    // median of the acknowledged alerts

	PatrolSessions   int `json:"patrol_sessions"`
	ScheduledPatrols int `json:"scheduled_patrols"` // decided
	Shifts           int `json:"shifts"`            // decided
	SLABreaches      int `json:"sla_breaches"`
	SOSAlerts        int `json:"sos_alerts"`
	SOSAcknowledged  int `json:"sos_acknowledged"`
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

func share(part, whole float64) *float64 {
	if whole == 0 {
		return nil
	}
	v := round1(part / whole)
	return &v
}

func median(v []float64) *float64 {
	if len(v) == 0 {
		return nil
	}
	s := slices.Sorted(slices.Values(v))
	mid := round1((s[(len(s)-1)/2] + s[len(s)/2]) / 2)
	return &mid
}

// Metrics computes the figures.
func (m Month) Metrics() Metrics {
	p := m.Patrols
	decidedPatrols := p.StartedOnTime + p.Late + p.Missed
	decidedShifts := m.Present + m.Late + m.Absent
	return Metrics{
		PatrolCompletionPct:   share(m.PatrolPctSum, float64(m.PatrolSessions)),
		ScheduleCompliancePct: share(float64(p.StartedOnTime)*100, float64(decidedPatrols)),
		AttendancePct:         share(float64(m.Present+m.Late)*100, float64(decidedShifts)),
		OnTimePct:             share(float64(m.Present)*100, float64(m.Present+m.Late)),
		SOSResponseMinutes:    median(m.SOSMinutes),
		PatrolSessions:        m.PatrolSessions,
		ScheduledPatrols:      decidedPatrols,
		Shifts:                decidedShifts,
		SLABreaches:           m.SLABreaches,
		SOSAlerts:             m.SOS,
		SOSAcknowledged:       len(m.SOSMinutes),
	}
}

// Keys of the rows, also the JSON names of Metrics and ScorecardTargets.
const (
	PatrolCompletion   = "patrol_completion_pct"
	ScheduleCompliance = "schedule_compliance_pct"
	Attendance         = "attendance_pct"
	OnTime             = "on_time_pct"
	SOSResponse        = "sos_response_minutes"
)

// Row is one measure with its target and the month before.
type Row struct {
	Key                       string
	Current, Previous, Target *float64
	Unanswered                int // SOS alerts of the month without a verified acknowledgement
}

// LowerIsBetter holds for times; the other rows are percentages.
func (r Row) LowerIsBetter() bool { return r.Key == SOSResponse }

// Met reports whether the target was reached; nil without a target or data.
// The response time covers answered alerts only, so one unanswered alert means
// the target was not met, however fast the others were.
func (r Row) Met() *bool {
	if r.Target == nil {
		return nil
	}
	if r.Unanswered > 0 {
		return new(bool)
	}
	if r.Current == nil {
		return nil
	}
	ok := *r.Current >= *r.Target
	if r.LowerIsBetter() {
		ok = *r.Current <= *r.Target
	}
	return &ok
}

// Change is the difference to the previous month, nil when either has no data.
func (r Row) Change() *float64 {
	if r.Current == nil || r.Previous == nil {
		return nil
	}
	v := round1(*r.Current - *r.Previous)
	return &v
}

// Rows pairs two months with the targets, in display order.
func Rows(cur, prev Metrics, t repository.ScorecardTargets) []Row {
	return []Row{
		{PatrolCompletion, cur.PatrolCompletionPct, prev.PatrolCompletionPct, t.PatrolCompletionPct, 0},
		{ScheduleCompliance, cur.ScheduleCompliancePct, prev.ScheduleCompliancePct, t.ScheduleCompliancePct, 0},
		{Attendance, cur.AttendancePct, prev.AttendancePct, t.AttendancePct, 0},
		{OnTime, cur.OnTimePct, prev.OnTimePct, t.OnTimePct, 0},
		{SOSResponse, cur.SOSResponseMinutes, prev.SOSResponseMinutes, t.SOSResponseMinutes, cur.SOSAlerts - cur.SOSAcknowledged},
	}
}

// Previous is the month before a valid "YYYY-MM".
func Previous(month string) string {
	m, err := time.Parse("2006-01", month)
	if err != nil {
		return ""
	}
	return m.AddDate(0, -1, 0).Format("2006-01")
}

// Collect reads one site's month, bounded in the site's time zone.
func Collect(ctx context.Context, db repository.DBTX, site *model.Site, month string) (Month, error) {
	loc := site.Location()
	from, to, err := service.MonthRange(month, loc)
	if err != nil {
		return Month{}, err
	}
	rows, err := repository.MonthlyRecap(ctx, db, site.ID, loc, from, to)
	if err != nil {
		return Month{}, err
	}
	t := repository.RecapTotals(rows)
	patrols, err := repository.PatrolComplianceTotals(ctx, db, site.ID, from, to)
	if err != nil {
		return Month{}, err
	}
	r, err := repository.SiteResponseCounts(ctx, db, site.ID, from, to)
	if err != nil {
		return Month{}, err
	}
	return Month{
		PatrolSessions: t.PatrolSessions, PatrolPctSum: t.PatrolCompletePct * float64(t.PatrolSessions),
		Patrols: patrols, Present: t.Present, Late: t.Late, Absent: t.Absent,
		SLABreaches: r.SLABreaches, SOS: r.SOS, SOSMinutes: r.SOSMinutes,
	}, nil
}
