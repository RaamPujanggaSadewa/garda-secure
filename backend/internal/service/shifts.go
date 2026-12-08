package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/securepatrol/backend/internal/model"
	"github.com/securepatrol/backend/internal/repository"
)

// GenerationHorizonDays is how far ahead concrete shifts are generated (D-003).
const GenerationHorizonDays = 14

// Occurrence is one concrete shift of a template.
type Occurrence struct {
	Start, End time.Time
}

// ValidateTemplate normalises and checks a template's fields.
func ValidateTemplate(t *model.ShiftTemplate) error {
	if _, err := parseClock(t.StartTime); err != nil {
		return BadRequest("invalid_start_time", "start_time must be HH:MM")
	}
	if _, err := parseClock(t.EndTime); err != nil {
		return BadRequest("invalid_end_time", "end_time must be HH:MM")
	}
	if t.StartTime == t.EndTime {
		return BadRequest("invalid_times", "start_time and end_time must differ")
	}
	if len(t.Weekdays) == 0 {
		return BadRequest("invalid_weekdays", "at least one weekday is required")
	}
	days := slices.Clone(t.Weekdays)
	slices.Sort(days)
	days = slices.Compact(days)
	for _, d := range days {
		if d < 1 || d > 7 {
			return BadRequest("invalid_weekdays", "weekdays must be 1 (Monday) … 7 (Sunday)")
		}
	}
	t.Weekdays = days
	from, err := time.Parse("2006-01-02", t.ValidFrom)
	if err != nil {
		return BadRequest("invalid_valid_from", "valid_from must be YYYY-MM-DD")
	}
	if t.ValidUntil != nil && *t.ValidUntil != "" {
		until, err := time.Parse("2006-01-02", *t.ValidUntil)
		if err != nil {
			return BadRequest("invalid_valid_until", "valid_until must be YYYY-MM-DD")
		}
		if until.Before(from) {
			return BadRequest("invalid_valid_until", "valid_until must not be before valid_from")
		}
	} else {
		t.ValidUntil = nil
	}
	return nil
}

// Occurrences expands a template into concrete shifts whose local start date
// lies in [fromDate, toDate] (inclusive, site-local calendar dates).
func Occurrences(t model.ShiftTemplate, loc *time.Location, fromDate, toDate time.Time) ([]Occurrence, error) {
	startClock, err := parseClock(t.StartTime)
	if err != nil {
		return nil, err
	}
	endClock, err := parseClock(t.EndTime)
	if err != nil {
		return nil, err
	}
	validFrom, err := time.ParseInLocation("2006-01-02", t.ValidFrom, loc)
	if err != nil {
		return nil, err
	}
	var validUntil *time.Time
	if t.ValidUntil != nil {
		u, err := time.ParseInLocation("2006-01-02", *t.ValidUntil, loc)
		if err != nil {
			return nil, err
		}
		validUntil = &u
	}

	var out []Occurrence
	day := time.Date(fromDate.Year(), fromDate.Month(), fromDate.Day(), 0, 0, 0, 0, loc)
	last := time.Date(toDate.Year(), toDate.Month(), toDate.Day(), 0, 0, 0, 0, loc)
	for ; !day.After(last); day = day.AddDate(0, 0, 1) {
		if day.Before(validFrom) || (validUntil != nil && day.After(*validUntil)) {
			continue
		}
		if !slices.Contains(t.Weekdays, isoWeekday(day)) {
			continue
		}
		start := time.Date(day.Year(), day.Month(), day.Day(), startClock.h, startClock.m, 0, 0, loc)
		endDay := day
		if endClock.minutes() <= startClock.minutes() {
			endDay = day.AddDate(0, 0, 1)
		}
		end := time.Date(endDay.Year(), endDay.Month(), endDay.Day(), endClock.h, endClock.m, 0, 0, loc)
		out = append(out, Occurrence{Start: start.UTC(), End: end.UTC()})
	}
	return out, nil
}

// upcoming are the template's occurrences up to the horizon that have not
// started yet.
func upcoming(t model.ShiftTemplate, loc *time.Location) ([]Occurrence, error) {
	if !t.Active {
		return nil, nil
	}
	now := Now()
	today := now.In(loc)
	occ, err := Occurrences(t, loc, today, today.AddDate(0, 0, GenerationHorizonDays))
	if err != nil {
		return nil, fmt.Errorf("expand template %s: %w", t.ID, err)
	}
	return slices.DeleteFunc(occ, func(o Occurrence) bool { return !o.Start.After(now) }), nil
}

// SkippedDays are the upcoming site-local dates on which the template has no
// shift because the guard has another one then.
func SkippedDays(ctx context.Context, db repository.DBTX, t model.ShiftTemplate, loc *time.Location) ([]string, error) {
	occ, err := upcoming(t, loc)
	if err != nil || len(occ) == 0 {
		return nil, err
	}
	starts, ends := make([]time.Time, len(occ)), make([]time.Time, len(occ))
	for i, o := range occ {
		starts[i], ends[i] = o.Start, o.End
	}
	skipped, err := repository.SkippedStarts(ctx, db, t.GuardID, t.ID, starts, ends)
	if err != nil {
		return nil, err
	}
	var days []string
	for _, s := range skipped {
		days = append(days, s.In(loc).Format("2006-01-02"))
	}
	return days, nil
}

// GenerateTemplateShifts inserts the template's future shifts up to the
// horizon. Occurrences that already started are skipped so a new template
// never creates shifts that would be flagged absent immediately, and so are
// occurrences while the guard has another shift: skipped counts those.
func GenerateTemplateShifts(ctx context.Context, db repository.DBTX, t model.ShiftTemplate, loc *time.Location) (added, skipped int, err error) {
	occ, err := upcoming(t, loc)
	if err != nil {
		return 0, 0, err
	}
	for _, o := range occ {
		ok, err := repository.InsertGeneratedShift(ctx, db, t.ID, t.GuardID, t.SiteID, o.Start, o.End)
		if err != nil {
			return added, 0, err
		}
		if ok {
			added++
		}
	}
	days, err := SkippedDays(ctx, db, t, loc)
	if err != nil {
		return added, 0, err
	}
	return added, len(days), nil
}

// BeyondHorizonClash reports whether [start, end) falls on an occurrence of
// the template that the generator has not reached yet. Within the horizon the
// shift rows themselves refuse; without this a one-off further ahead would take
// the template's day with no one told.
func BeyondHorizonClash(t model.ShiftTemplate, loc *time.Location, start, end, now time.Time) (bool, error) {
	// The first day after the horizon.
	horizon := now.In(loc).AddDate(0, 0, GenerationHorizonDays+1)
	first := start.In(loc).AddDate(0, 0, -1) // a night shift from the day before
	if first.Before(horizon) {
		first = horizon
	}
	occ, err := Occurrences(t, loc, first, end.In(loc))
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(occ, func(o Occurrence) bool { return o.Start.Before(end) && start.Before(o.End) }), nil
}

// CheckOneOffClash refuses a hand-made shift on a day an active template of the
// guard will generate later.
func CheckOneOffClash(ctx context.Context, db repository.DBTX, guardID string, start, end time.Time) error {
	templates, err := repository.ListGuardTemplates(ctx, db, guardID)
	if err != nil {
		return err
	}
	for _, t := range templates {
		site, err := repository.GetSite(ctx, db, t.SiteID)
		if err != nil {
			return err
		}
		clash, err := BeyondHorizonClash(t, site.Location(), start, end, Now())
		if err != nil {
			return err
		}
		if clash {
			return ShiftOverlap()
		}
	}
	return nil
}

// TemplatesOverlap reports whether two templates of one guard would ever put
// them in two places at once. The weekly pattern repeats, so the horizon from
// the later start of the two shows every collision (sites without DST).
func TemplatesOverlap(a model.ShiftTemplate, aLoc *time.Location, b model.ShiftTemplate, bLoc *time.Location, now time.Time) (bool, error) {
	from := now
	for _, d := range []string{a.ValidFrom, b.ValidFrom} {
		v, err := time.Parse("2006-01-02", d)
		if err != nil {
			return false, err
		}
		if v.After(from) {
			from = v
		}
	}
	// A day either side: the two sites may be on different dates.
	first, last := from.AddDate(0, 0, -1), from.AddDate(0, 0, GenerationHorizonDays)
	as, err := Occurrences(a, aLoc, first, last)
	if err != nil {
		return false, err
	}
	bs, err := Occurrences(b, bLoc, first, last)
	if err != nil {
		return false, err
	}
	for _, x := range as {
		for _, y := range bs {
			if x.Start.Before(y.End) && y.Start.Before(x.End) && x.End.After(now) && y.End.After(now) {
				return true, nil
			}
		}
	}
	return false, nil
}

// CheckTemplateClash refuses an active template that collides with another
// active template of the same guard. Call it in the transaction that writes t.
func CheckTemplateClash(ctx context.Context, db repository.DBTX, t model.ShiftTemplate, loc *time.Location) error {
	if !t.Active {
		return nil
	}
	if err := repository.LockRoster(ctx, db, t.GuardID); err != nil {
		return err
	}
	others, err := repository.ListGuardTemplates(ctx, db, t.GuardID)
	if err != nil {
		return err
	}
	for _, o := range others {
		if o.ID == t.ID {
			continue
		}
		site, err := repository.GetSite(ctx, db, o.SiteID)
		if err != nil {
			return err
		}
		clash, err := TemplatesOverlap(t, loc, o, site.Location(), Now())
		if err != nil {
			return err
		}
		if clash {
			return ShiftOverlap()
		}
	}
	return nil
}

// ShiftOverlap is the refusal of a second shift at the same time. It never
// says where the other one is: that site may be outside the caller's view.
func ShiftOverlap() *Error {
	return Conflict("shift_overlap", "the guard already has a shift at that time")
}

// RegenerateTemplateShifts replaces a template's future shifts (those without
// attendance) after the template was edited.
func RegenerateTemplateShifts(ctx context.Context, db repository.DBTX, t model.ShiftTemplate, loc *time.Location) (added, skipped int, err error) {
	if _, err := repository.DeleteFutureTemplateShifts(ctx, db, t.ID, Now()); err != nil {
		return 0, 0, err
	}
	if err := CheckTemplateClash(ctx, db, t, loc); err != nil {
		return 0, 0, err
	}
	return GenerateTemplateShifts(ctx, db, t, loc)
}

// SkippedTemplate is an active template with upcoming days that got no shift
// because the guard has another one then: a post that may be uncovered.
type SkippedTemplate struct {
	TemplateID, SiteID, GuardID string
	Days                        int
}

// GenerateAllShifts runs the generator for every active template. A failing
// template does not stop the others; the errors are joined (audit BE-R4).
func GenerateAllShifts(ctx context.Context, db repository.DBTX) (added int, left []SkippedTemplate, err error) {
	templates, err := repository.ListActiveShiftTemplates(ctx, db)
	if err != nil {
		return 0, nil, err
	}
	sites := map[string]*time.Location{}
	total := 0
	var errs []error
	for _, t := range templates {
		loc, ok := sites[t.SiteID]
		if !ok {
			site, err := repository.GetSite(ctx, db, t.SiteID)
			if err != nil {
				errs = append(errs, fmt.Errorf("template %s: %w", t.ID, err))
				continue
			}
			loc = site.Location()
			sites[t.SiteID] = loc
		}
		n, skipped, err := GenerateTemplateShifts(ctx, db, t, loc)
		if err != nil {
			errs = append(errs, fmt.Errorf("template %s: %w", t.ID, err))
			continue
		}
		total += n
		if skipped > 0 {
			left = append(left, SkippedTemplate{TemplateID: t.ID, SiteID: t.SiteID, GuardID: t.GuardID, Days: skipped})
		}
	}
	if len(errs) > 0 {
		return total, left, fmt.Errorf("%d/%d templates failed: %w", len(errs), len(templates), errors.Join(errs...))
	}
	return total, left, nil
}

type clock struct{ h, m int }

func (c clock) minutes() int { return c.h*60 + c.m }

func parseClock(s string) (clock, error) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return clock{}, err
	}
	return clock{t.Hour(), t.Minute()}, nil
}

// isoWeekday returns 1 (Monday) … 7 (Sunday).
func isoWeekday(t time.Time) int16 {
	return [...]int16{7, 1, 2, 3, 4, 5, 6}[t.Weekday()]
}
