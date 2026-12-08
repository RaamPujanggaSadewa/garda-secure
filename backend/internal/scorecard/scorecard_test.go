package scorecard

import (
	"testing"

	"github.com/securepatrol/backend/internal/repository"
)

func val(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

func eq(t *testing.T, what string, got *float64, want any) {
	t.Helper()
	if val(got) != want {
		t.Errorf("%s = %v, want %v", what, val(got), want)
	}
}

// No data is "no figure", never 0 % or 100 %.
func TestMetricsWithoutData(t *testing.T) {
	m := Month{}.Metrics()
	eq(t, "patrol completion", m.PatrolCompletionPct, nil)
	eq(t, "schedule compliance", m.ScheduleCompliancePct, nil)
	eq(t, "attendance", m.AttendancePct, nil)
	eq(t, "on time", m.OnTimePct, nil)
	eq(t, "sos response", m.SOSResponseMinutes, nil)
}

// The sites of a client add up by counts, not by averaging their percentages.
func TestAddWeighsSitesByTheirCounts(t *testing.T) {
	sum := Month{
		PatrolSessions: 1, PatrolPctSum: 100, Present: 9, Late: 1, SLABreaches: 2, SOS: 2, SOSMinutes: []float64{2, 30},
		Patrols: repository.ComplianceCounts{StartedOnTime: 1, Late: 1},
	}
	sum.Add(Month{
		PatrolSessions: 3, PatrolPctSum: 150, Absent: 10, SLABreaches: 1, SOS: 2, SOSMinutes: []float64{4},
		Patrols: repository.ComplianceCounts{Missed: 6, Pending: 5},
	})
	m := sum.Metrics()
	eq(t, "patrol completion", m.PatrolCompletionPct, 62.5)     // 250 / 4 sessions
	eq(t, "schedule compliance", m.ScheduleCompliancePct, 12.5) // 1 of 8 decided
	eq(t, "attendance", m.AttendancePct, 50.0)                  // 10 of 20 shifts
	eq(t, "on time", m.OnTimePct, 90.0)                         // 9 of 10 attended
	eq(t, "sos response", m.SOSResponseMinutes, 4.0)            // median of 2, 4, 30
	if m.SOSAlerts != 4 || m.SOSAcknowledged != 3 || m.SLABreaches != 3 || m.PatrolSessions != 4 || m.ScheduledPatrols != 8 || m.Shifts != 20 {
		t.Errorf("counts = %+v", m)
	}
	eq(t, "median of two", Month{SOS: 2, SOSMinutes: []float64{3, 4}}.Metrics().SOSResponseMinutes, 3.5)
}

func TestRowsCompareWithTargetAndPreviousMonth(t *testing.T) {
	cur := Month{Present: 9, Late: 1, SOS: 1, SOSMinutes: []float64{6}}.Metrics()
	prev := Month{Present: 8, Absent: 2, SOS: 1, SOSMinutes: []float64{4}}.Metrics()
	target := func(v float64) *float64 { return &v }
	rows := map[string]Row{}
	for _, r := range Rows(cur, prev, repository.ScorecardTargets{AttendancePct: target(100), SOSResponseMinutes: target(5), PatrolCompletionPct: target(90)}) {
		rows[r.Key] = r
	}
	met := func(key string, want any) {
		t.Helper()
		var got any
		if m := rows[key].Met(); m != nil {
			got = *m
		}
		if got != want {
			t.Errorf("%s met = %v, want %v", key, got, want)
		}
	}
	met(Attendance, true)      // exactly on target
	met(SOSResponse, false)    // 6 min is over the 5 min limit
	met(PatrolCompletion, nil) // no data
	met(OnTime, nil)           // no target
	eq(t, "attendance change", rows[Attendance].Change(), 20.0)
	eq(t, "sos change", rows[SOSResponse].Change(), 2.0)
	eq(t, "on time change", rows[OnTime].Change(), -10.0)
	eq(t, "no data change", rows[PatrolCompletion].Change(), nil)
}

// A median of the answered alerts alone must never read as "met".
func TestUnansweredAlertsNeverMeetTheResponseTarget(t *testing.T) {
	limit := 5.0
	row := func(m Month, target *float64) Row {
		for _, r := range Rows(m.Metrics(), Metrics{}, repository.ScorecardTargets{SOSResponseMinutes: target}) {
			if r.Key == SOSResponse {
				return r
			}
		}
		panic("no SOS row")
	}
	for name, m := range map[string]Month{
		"one of ten answered, fast": {SOS: 10, SOSMinutes: []float64{1}},
		"none answered":             {SOS: 2},
	} {
		r := row(m, &limit)
		if met := r.Met(); met == nil || *met {
			t.Errorf("%s: met = %v, want not met", name, met)
		}
		if want := m.SOS - len(m.SOSMinutes); r.Unanswered != want {
			t.Errorf("%s: unanswered = %d, want %d", name, r.Unanswered, want)
		}
		if row(m, nil).Met() != nil {
			t.Errorf("%s: a verdict without a target", name)
		}
	}
	if met := row(Month{}, &limit).Met(); met != nil {
		t.Errorf("no alerts: met = %v, want no verdict", *met)
	}
}

func TestPreviousMonth(t *testing.T) {
	for month, want := range map[string]string{"2026-03": "2026-02", "2027-01": "2026-12"} {
		if got := Previous(month); got != want {
			t.Errorf("Previous(%s) = %s, want %s", month, got, want)
		}
	}
}
