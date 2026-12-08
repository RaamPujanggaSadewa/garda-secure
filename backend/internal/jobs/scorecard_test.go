package jobs

import (
	"regexp"
	"strings"
	"testing"

	"github.com/securepatrol/backend/internal/model"
	"github.com/securepatrol/backend/internal/repository"
	"github.com/securepatrol/backend/internal/scorecard"
)

func TestScorecardEmail(t *testing.T) {
	target := func(v float64) *float64 { return &v }
	cur := scorecard.Month{Present: 3, Absent: 1, SOS: 2, SOSMinutes: []float64{4}, SLABreaches: 2}.Metrics()
	prev := scorecard.Month{Present: 1}.Metrics()
	targets := repository.ScorecardTargets{AttendancePct: target(90), SOSResponseMinutes: target(5)}
	site := &model.Site{Name: "Gudang <A>", ConfigJSON: []byte(`{"language":"id"}`)}
	html, text := scorecardMail(site, "2026-08", cur, prev, targets)
	for _, want := range []string{
		"<h2>Rapor layanan 2026-08 — Gudang &lt;A&gt;</h2>",
		"<td>Kehadiran</td><td>75,0%</td><td>100,0%</td><td>-25,0</td><td>≥ 90,0% (belum tercapai)</td>",
		"<td>Waktu respons SOS (median)</td><td>4,0 menit</td><td>-</td><td>-</td><td>≤ 5,0 menit (belum tercapai, 1 belum ditanggapi)</td>",
		"SOS: 2, ditanggapi 1. Batas waktu titik periksa terlewat: 2.",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("HTML lacks %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, "Kelengkapan patroli") {
		t.Errorf("a measure without data or target is listed: %s", html)
	}
	if want := "- Kehadiran: 75,0% (bulan lalu 100,0%; target ≥ 90,0%, belum tercapai)"; !strings.Contains(text, want) {
		t.Errorf("text lacks %q:\n%s", want, text)
	}
	site.ConfigJSON = []byte(`{"language":"en"}`)
	_, text = scorecardMail(site, "2026-08", cur, prev, targets)
	if want := "- Attendance: 75.0% (previous month 100.0%; target ≥ 90.0%, not met)"; !strings.Contains(text, want) {
		t.Errorf("text lacks %q:\n%s", want, text)
	}
	if html, text := scorecardMail(site, "2026-08", scorecard.Metrics{}, scorecard.Metrics{}, repository.ScorecardTargets{}); html != "" || text != "" {
		t.Errorf("nothing measured and no target, yet: %q %q", html, text)
	}
}

// Counts and last month's figures stay when this month has no figure.
func TestScorecardEmailKeepsCountsAndTrend(t *testing.T) {
	site := &model.Site{Name: "Gudang A", ConfigJSON: []byte(`{"language":"en"}`)}
	unanswered := scorecard.Month{SOS: 2}.Metrics()
	html, text := scorecardMail(site, "2026-08", unanswered, scorecard.Metrics{}, repository.ScorecardTargets{})
	want := "SOS: 2, answered 0. Missed checkpoint time limits: 0."
	if !strings.Contains(html, want) || !strings.Contains(text, want) || strings.Contains(html, "<table") {
		t.Errorf("only unanswered alerts: %q %q", html, text)
	}
	limit := 5.0
	_, text = scorecardMail(site, "2026-08", unanswered, scorecard.Metrics{}, repository.ScorecardTargets{SOSResponseMinutes: &limit})
	if want := "- SOS response time (median): - (previous month -; target ≤ 5.0 min, not met, 2 unanswered)"; !strings.Contains(text, want) {
		t.Errorf("text lacks %q:\n%s", want, text)
	}
	before := scorecard.Month{Present: 1}.Metrics()
	_, text = scorecardMail(site, "2026-08", scorecard.Metrics{}, before, repository.ScorecardTargets{})
	if want := "- Attendance: - (previous month 100.0%)"; !strings.Contains(text, want) {
		t.Errorf("text lacks %q:\n%s", want, text)
	}
}

// The Indonesian monthly e-mail follows docs/glossary.md.
func TestIndonesianMonthlyEmailGlossary(t *testing.T) {
	rows, totals := recapFixture()
	site := &model.Site{ID: "s1", Name: "Gudang A", ConfigJSON: []byte(`{"language":"id"}`)}
	every := scorecard.Month{PatrolSessions: 1, Present: 1, SOS: 1, SOSMinutes: []float64{1},
		Patrols: repository.ComplianceCounts{StartedOnTime: 1}}.Metrics()
	html, text := scorecardMail(site, "2026-08", every, every, repository.ScorecardTargets{})
	all := html + text + recapHTML(site, "2026-08", rows, totals, "") + recapText(site, "2026-08", rows, totals, "")
	banned := regexp.MustCompile(`(?i)\b(petugas|galat|mnt|silakan|guard|e-mail)\b|sinkron|!`)
	if found := banned.FindString(all); found != "" {
		t.Errorf("banned word %q in:\n%s", found, all)
	}
	if !strings.Contains(all, "Satpam") {
		t.Errorf("no Satpam in:\n%s", all)
	}
}
