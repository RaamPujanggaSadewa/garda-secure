package jobs

import (
	"context"
	"fmt"
	"html"
	"strings"

	"github.com/securepatrol/backend/internal/model"
	"github.com/securepatrol/backend/internal/repository"
	"github.com/securepatrol/backend/internal/scorecard"
)

// scorecardLabels are the scorecard texts of the monthly e-mail (TAQ-28).
type scorecardLabels struct {
	title, measure, previous, change, target, met, unmet, unanswered, minutes, counts string
	rows                                                                              map[string]string
}

var scorecardLabelsByLang = map[string]scorecardLabels{
	"en": {
		title: "Service scorecard", measure: "Measure", previous: "previous month", change: "Change", target: "target",
		met: "met", unmet: "not met", unanswered: "unanswered", minutes: " min",
		counts: "SOS: %d, answered %d. Missed checkpoint time limits: %d.",
		rows: map[string]string{
			scorecard.PatrolCompletion: "Patrol completion", scorecard.ScheduleCompliance: "Patrol schedule compliance",
			scorecard.Attendance: "Attendance", scorecard.OnTime: "On time", scorecard.SOSResponse: "SOS response time (median)",
		},
	},
	"id": {
		title: "Rapor layanan", measure: "Ukuran", previous: "bulan lalu", change: "Perubahan", target: "target",
		met: "tercapai", unmet: "belum tercapai", unanswered: "belum ditanggapi", minutes: " menit",
		counts: "SOS: %d, ditanggapi %d. Batas waktu titik periksa terlewat: %d.",
		rows: map[string]string{
			scorecard.PatrolCompletion: "Kelengkapan patroli", scorecard.ScheduleCompliance: "Kepatuhan jadwal patroli",
			scorecard.Attendance: "Kehadiran", scorecard.OnTime: "Tepat waktu", scorecard.SOSResponse: "Waktu respons SOS (median)",
		},
	},
}

// scorecardMail renders the scorecard of one site as HTML and as plain text,
// both empty when there is nothing at all to report. It holds only the
// site it is sent for: a site's recipients are not the client's recipients.
func scorecardMail(site *model.Site, month string, cur, prev scorecard.Metrics, t repository.ScorecardTargets) (string, string) {
	lang := site.Config().Language
	if lang != "en" {
		lang = "id"
	}
	l, en := scorecardLabelsByLang[lang], lang == "en"
	var rows []scorecard.Row
	for _, r := range scorecard.Rows(cur, prev, t) {
		if r.Current != nil || r.Previous != nil || r.Target != nil {
			rows = append(rows, r)
		}
	}
	if len(rows) == 0 && cur.SOSAlerts == 0 && cur.SLABreaches == 0 {
		return "", ""
	}
	value := func(r scorecard.Row, v *float64) string {
		switch {
		case v == nil:
			return "-"
		case r.LowerIsBetter():
			return dec1(*v, en) + l.minutes
		}
		return dec1(*v, en) + "%"
	}
	goal := func(r scorecard.Row) (string, string) {
		if r.Target == nil {
			return "-", ""
		}
		sign := "≥ "
		if r.LowerIsBetter() {
			sign = "≤ "
		}
		met := r.Met()
		switch {
		case met == nil:
			return sign + value(r, r.Target), ""
		case *met:
			return sign + value(r, r.Target), l.met
		case r.Unanswered > 0:
			return sign + value(r, r.Target), fmt.Sprintf("%s, %d %s", l.unmet, r.Unanswered, l.unanswered)
		}
		return sign + value(r, r.Target), l.unmet
	}

	title := fmt.Sprintf("%s %s — %s", l.title, month, site.Name)
	counts := fmt.Sprintf(l.counts, cur.SOSAlerts, cur.SOSAcknowledged, cur.SLABreaches)
	var h, text strings.Builder
	fmt.Fprintf(&h, "<h2>%s</h2>", html.EscapeString(title))
	if len(rows) > 0 {
		h.WriteString(`<table border="1" cellpadding="4" cellspacing="0" style="border-collapse:collapse;font-family:sans-serif;font-size:13px">`)
		fmt.Fprintf(&h, "<tr><th>%s</th><th>%s</th><th>%s</th><th>%s</th><th>Target</th></tr>",
			l.measure, month, scorecard.Previous(month), l.change)
	}
	text.WriteString(title + "\n")
	for _, r := range rows {
		change := "-"
		if d := r.Change(); d != nil {
			change = dec1(*d, en)
			if *d > 0 {
				change = "+" + change
			}
		}
		target, verdict := goal(r)
		cell := target
		note := l.previous + " " + value(r, r.Previous)
		if r.Target != nil {
			note += "; " + l.target + " " + target
		}
		if verdict != "" {
			cell += " (" + verdict + ")"
			note += ", " + verdict
		}
		fmt.Fprintf(&h, "<tr><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>",
			l.rows[r.Key], value(r, r.Current), value(r, r.Previous), change, cell)
		fmt.Fprintf(&text, "- %s: %s (%s)\n", l.rows[r.Key], value(r, r.Current), note)
	}
	if len(rows) > 0 {
		h.WriteString("</table>")
	}
	fmt.Fprintf(&h, "<p>%s</p>", counts)
	text.WriteString(counts)
	return h.String(), text.String()
}

// siteScorecard is scorecardMail for a site's month against the one before.
func (s *Scheduler) siteScorecard(ctx context.Context, site *model.Site, month string) (string, string, error) {
	cur, err := scorecard.Collect(ctx, s.pool, site, month)
	if err != nil {
		return "", "", err
	}
	prev, err := scorecard.Collect(ctx, s.pool, site, scorecard.Previous(month))
	if err != nil {
		return "", "", err
	}
	realm := ""
	if site.KeycloakRealm != nil {
		realm = *site.KeycloakRealm
	}
	targets, err := repository.ScorecardTargetsFor(ctx, s.pool, site.ClientOrgID, realm)
	if err != nil {
		return "", "", err
	}
	h, text := scorecardMail(site, month, cur.Metrics(), prev.Metrics(), targets)
	return h, text, nil
}
