package repository

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/securepatrol/backend/internal/model"
)

// ── Shift templates ──────────────────────────────────────────────────────────

const templateColumns = `id, site_id, guard_id,
	to_char(start_time, 'HH24:MI'), to_char(end_time, 'HH24:MI'), weekdays,
	to_char(valid_from, 'YYYY-MM-DD'), to_char(valid_until, 'YYYY-MM-DD'),
	active, created_at, updated_at`

func scanTemplate(row pgx.Row) (model.ShiftTemplate, error) {
	var t model.ShiftTemplate
	err := row.Scan(&t.ID, &t.SiteID, &t.GuardID, &t.StartTime, &t.EndTime, &t.Weekdays,
		&t.ValidFrom, &t.ValidUntil, &t.Active, &t.CreatedAt, &t.UpdatedAt)
	return t, err
}

func scanTemplateRows(rows pgx.Rows) (model.ShiftTemplate, error) { return scanTemplate(rows) }

// ListShiftTemplates returns the templates of a site.
func ListShiftTemplates(ctx context.Context, db DBTX, siteID string) ([]model.ShiftTemplate, error) {
	rows, err := db.Query(ctx,
		`SELECT `+templateColumns+` FROM shift_templates WHERE site_id = $1 ORDER BY start_time, created_at`, siteID)
	if err != nil {
		return nil, fmt.Errorf("ListShiftTemplates: %w", err)
	}
	return collect(rows, scanTemplateRows)
}

// ListActiveShiftTemplates returns every active template; used by the generator.
func ListActiveShiftTemplates(ctx context.Context, db DBTX) ([]model.ShiftTemplate, error) {
	rows, err := db.Query(ctx, `SELECT `+templateColumns+` FROM shift_templates
		WHERE active AND site_id IN (SELECT id FROM sites WHERE active)
		ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("ListActiveShiftTemplates: %w", err)
	}
	return collect(rows, scanTemplateRows)
}

// GetShiftTemplate retrieves a template by ID.
func GetShiftTemplate(ctx context.Context, db DBTX, id string) (*model.ShiftTemplate, error) {
	t, err := scanTemplate(db.QueryRow(ctx, `SELECT `+templateColumns+` FROM shift_templates WHERE id = $1`, id))
	if err != nil {
		return nil, mapNoRows(err)
	}
	return &t, nil
}

// CreateShiftTemplate inserts a template.
func CreateShiftTemplate(ctx context.Context, db DBTX, t model.ShiftTemplate) (*model.ShiftTemplate, error) {
	out, err := scanTemplate(db.QueryRow(ctx, `
		INSERT INTO shift_templates (site_id, guard_id, start_time, end_time, weekdays, valid_from, valid_until, active)
		VALUES ($1, $2, $3::time, $4::time, $5, $6::date, $7::date, $8)
		RETURNING `+templateColumns,
		t.SiteID, t.GuardID, t.StartTime, t.EndTime, t.Weekdays, t.ValidFrom, t.ValidUntil, t.Active))
	if err != nil {
		return nil, fmt.Errorf("CreateShiftTemplate: %w", err)
	}
	return &out, nil
}

// UpdateShiftTemplate replaces the editable fields of a template.
func UpdateShiftTemplate(ctx context.Context, db DBTX, t model.ShiftTemplate) (*model.ShiftTemplate, error) {
	out, err := scanTemplate(db.QueryRow(ctx, `
		UPDATE shift_templates
		SET guard_id = $2, start_time = $3::time, end_time = $4::time, weekdays = $5,
		    valid_from = $6::date, valid_until = $7::date, active = $8, updated_at = now()
		WHERE id = $1
		RETURNING `+templateColumns,
		t.ID, t.GuardID, t.StartTime, t.EndTime, t.Weekdays, t.ValidFrom, t.ValidUntil, t.Active))
	if err != nil {
		return nil, mapNoRows(err)
	}
	return &out, nil
}

// DeleteShiftTemplate removes a template. Generated shifts keep existing with
// template_id set to NULL; callers remove the future ones first.
func DeleteShiftTemplate(ctx context.Context, db DBTX, id string) error {
	tag, err := db.Exec(ctx, `DELETE FROM shift_templates WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("DeleteShiftTemplate: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ── Concrete shifts ──────────────────────────────────────────────────────────

const shiftColumns = `id, guard_id, site_id, template_id, start_time, end_time, created_at`

func scanShift(row pgx.Row) (model.Shift, error) {
	var s model.Shift
	err := row.Scan(&s.ID, &s.GuardID, &s.SiteID, &s.TemplateID, &s.StartTime, &s.EndTime, &s.CreatedAt)
	return s, err
}

func scanShiftRows(rows pgx.Rows) (model.Shift, error) { return scanShift(rows) }

// ListShifts returns the shifts of a site starting in [from, to), optionally
// for one guard.
func ListShifts(ctx context.Context, db DBTX, siteID, guardID string, from, to time.Time) ([]model.Shift, error) {
	rows, err := db.Query(ctx, `
		SELECT `+shiftColumns+` FROM shifts
		WHERE site_id = $1 AND start_time >= $2 AND start_time < $3
		  AND ($4 = '' OR guard_id::text = $4)
		ORDER BY start_time`, siteID, from, to, guardID)
	if err != nil {
		return nil, fmt.Errorf("ListShifts: %w", err)
	}
	return collect(rows, scanShiftRows)
}

// GetShift retrieves a shift by ID.
func GetShift(ctx context.Context, db DBTX, id string) (*model.Shift, error) {
	s, err := scanShift(db.QueryRow(ctx, `SELECT `+shiftColumns+` FROM shifts WHERE id = $1`, id))
	if err != nil {
		return nil, mapNoRows(err)
	}
	return &s, nil
}

// CreateShift inserts a one-off shift (no template).
func CreateShift(ctx context.Context, db DBTX, guardID, siteID string, start, end time.Time) (*model.Shift, error) {
	s, err := scanShift(db.QueryRow(ctx, `
		INSERT INTO shifts (guard_id, site_id, start_time, end_time)
		VALUES ($1, $2, $3, $4)
		RETURNING `+shiftColumns, guardID, siteID, start, end))
	if err != nil {
		return nil, fmt.Errorf("CreateShift: %w", err)
	}
	return &s, nil
}

// InsertGeneratedShift inserts a shift for a template occurrence; it is a
// no-op when that occurrence already exists, the guard has another shift at
// that time or is not active. Returns whether a row was added.
func InsertGeneratedShift(ctx context.Context, db DBTX, templateID, guardID, siteID string, start, end time.Time) (bool, error) {
	tag, err := db.Exec(ctx, `
		INSERT INTO shifts (template_id, guard_id, site_id, start_time, end_time)
		SELECT $1::uuid, $2::uuid, $3::uuid, $4::timestamptz, $5::timestamptz
		WHERE NOT EXISTS (SELECT 1 FROM shifts s
		  WHERE s.guard_id = $2 AND s.start_time < $5 AND s.end_time > $4)
		  AND EXISTS (SELECT 1 FROM guards g WHERE g.id = $2 AND g.status = 'active')
		ON CONFLICT (template_id, start_time) WHERE template_id IS NOT NULL DO NOTHING`,
		templateID, guardID, siteID, start, end)
	if err != nil {
		return false, fmt.Errorf("InsertGeneratedShift: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// LockRoster holds the guard's roster lock (migration 019) until commit.
func LockRoster(ctx context.Context, db DBTX, guardID string) error {
	if _, err := db.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('shift:' || $1::text, 0))`, guardID); err != nil {
		return fmt.Errorf("LockRoster: %w", err)
	}
	return nil
}

// SkippedStarts returns which of the occurrences [starts[i], ends[i]) of a
// template have no shift of it while the guard has another one then.
func SkippedStarts(ctx context.Context, db DBTX, guardID, templateID string, starts, ends []time.Time) ([]time.Time, error) {
	rows, err := db.Query(ctx, `
		SELECT o.s FROM unnest($3::timestamptz[], $4::timestamptz[]) AS o(s, e)
		WHERE NOT EXISTS (SELECT 1 FROM shifts WHERE template_id = $2 AND start_time = o.s)
		  AND EXISTS (SELECT 1 FROM shifts WHERE guard_id = $1 AND template_id IS DISTINCT FROM $2::uuid
		    AND start_time < o.e AND end_time > o.s)
		ORDER BY o.s`, guardID, templateID, starts, ends)
	if err != nil {
		return nil, fmt.Errorf("SkippedStarts: %w", err)
	}
	return collect(rows, func(r pgx.Rows) (time.Time, error) {
		var t time.Time
		err := r.Scan(&t)
		return t, err
	})
}

// ListGuardTemplates returns the guard's templates that generate shifts, at
// any site.
func ListGuardTemplates(ctx context.Context, db DBTX, guardID string) ([]model.ShiftTemplate, error) {
	rows, err := db.Query(ctx, `SELECT `+templateColumns+` FROM shift_templates
		WHERE guard_id = $1 AND active AND site_id IN (SELECT id FROM sites WHERE active)`, guardID)
	if err != nil {
		return nil, fmt.Errorf("ListGuardTemplates: %w", err)
	}
	return collect(rows, scanTemplateRows)
}

// CloseRoster ends the guard's planned work at sites they no longer work at:
// templates stop generating and future shifts without attendance are removed.
func CloseRoster(ctx context.Context, db DBTX, guardID string, after time.Time) error {
	const left = ` NOT IN (SELECT g.site_id FROM guards g WHERE g.id = $1 AND g.site_id IS NOT NULL
		UNION SELECT p.site_id FROM guard_sites p WHERE p.guard_id = $1 AND p.ended_at IS NULL)`
	if _, err := db.Exec(ctx, `UPDATE shift_templates SET active = false, updated_at = now()
		WHERE guard_id = $1 AND active AND site_id`+left, guardID); err != nil {
		return fmt.Errorf("CloseRoster templates: %w", err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM shifts s WHERE s.guard_id = $1 AND s.start_time > $2
		AND NOT EXISTS (SELECT 1 FROM attendance_records a WHERE a.shift_id = s.id)
		AND s.site_id`+left, guardID, after); err != nil {
		return fmt.Errorf("CloseRoster shifts: %w", err)
	}
	return nil
}

// DeleteFutureTemplateShifts removes a template's shifts that start after
// `after` and have no attendance yet, so the template can be regenerated.
// Shifts that still carry a deactivated guard's SOS (see onShift) are detached
// from the template and kept: nothing would generate them again.
func DeleteFutureTemplateShifts(ctx context.Context, db DBTX, templateID string, after time.Time) (int64, error) {
	if _, err := db.Exec(ctx, `
		UPDATE shifts s SET template_id = NULL FROM guards g
		WHERE s.template_id = $1 AND s.start_time > $2 AND g.id = s.guard_id AND g.status <> 'active'
		  AND s.start_time <= g.deactivated_at + `+afterDeactivation, templateID, after); err != nil {
		return 0, fmt.Errorf("DeleteFutureTemplateShifts keep: %w", err)
	}
	tag, err := db.Exec(ctx, `
		DELETE FROM shifts s
		WHERE s.template_id = $1 AND s.start_time > $2
		  AND NOT EXISTS (SELECT 1 FROM attendance_records a WHERE a.shift_id = s.id)`,
		templateID, after)
	if err != nil {
		return 0, fmt.Errorf("DeleteFutureTemplateShifts: %w", err)
	}
	return tag.RowsAffected(), nil
}

// UpdateShift changes guard and times of a single shift. The shift is
// detached from its template so regeneration will not overwrite the edit.
func UpdateShift(ctx context.Context, db DBTX, id, guardID string, start, end time.Time) (*model.Shift, error) {
	s, err := scanShift(db.QueryRow(ctx, `
		UPDATE shifts SET guard_id = $2, start_time = $3, end_time = $4, template_id = NULL
		WHERE id = $1
		RETURNING `+shiftColumns, id, guardID, start, end))
	if err != nil {
		return nil, mapNoRows(err)
	}
	return &s, nil
}

// DeleteShift removes a shift that has no attendance record.
func DeleteShift(ctx context.Context, db DBTX, id string) error {
	tag, err := db.Exec(ctx, `
		DELETE FROM shifts s WHERE s.id = $1
		  AND NOT EXISTS (SELECT 1 FROM attendance_records a WHERE a.shift_id = s.id)`, id)
	if err != nil {
		return fmt.Errorf("DeleteShift: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// LockShift row-locks a shift for the rest of the transaction, so a clock-in
// and the absent auto-flag (or two identical clock-in retries) are
// serialised per shift.
func LockShift(ctx context.Context, db DBTX, id string) error {
	var x int
	if err := db.QueryRow(ctx, `SELECT 1 FROM shifts WHERE id = $1 FOR UPDATE`, id).Scan(&x); err != nil {
		return mapNoRows(err)
	}
	return nil
}

// FindShiftForClockIn returns the guard's shift at a site whose clock-in
// window contains t: [start - window, end). The latest-starting match wins.
func FindShiftForClockIn(ctx context.Context, db DBTX, guardID, siteID string, t time.Time, window time.Duration) (*model.Shift, error) {
	s, err := scanShift(db.QueryRow(ctx, `
		SELECT `+shiftColumns+` FROM shifts
		WHERE guard_id = $1 AND site_id = $2
		  AND start_time - $4::interval <= $3 AND $3 < end_time
		ORDER BY start_time DESC
		LIMIT 1`, guardID, siteID, t, window))
	if err != nil {
		return nil, mapNoRows(err)
	}
	return &s, nil
}

// CurrentOrNextShift returns the guard's shift at a site that has not ended
// yet (the running one, else the next one), or ErrNotFound.
func CurrentOrNextShift(ctx context.Context, db DBTX, guardID, siteID string, now time.Time) (*model.Shift, error) {
	s, err := scanShift(db.QueryRow(ctx, `
		SELECT `+shiftColumns+` FROM shifts
		WHERE guard_id = $1 AND site_id = $2 AND end_time > $3
		ORDER BY start_time
		LIMIT 1`, guardID, siteID, now))
	if err != nil {
		return nil, mapNoRows(err)
	}
	return &s, nil
}

// OnDuty reports whether the guard is on a shift at the site at now: inside its
// clock window without a clock-out, or clocked in without a shift in the last
// day.
func OnDuty(ctx context.Context, db DBTX, guardID, siteID string, now time.Time, window time.Duration) (bool, error) {
	var on bool
	err := db.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM shifts s WHERE s.guard_id = $1 AND s.site_id = $2
			AND s.start_time <= $3 AND s.end_time > $4
			AND NOT EXISTS (SELECT 1 FROM attendance_records a WHERE a.shift_id = s.id AND a.clock_out_at IS NOT NULL))
		OR EXISTS (SELECT 1 FROM attendance_records a WHERE a.guard_id = $1 AND a.site_id = $2 AND a.shift_id IS NULL
			AND a.clock_out_at IS NULL AND a.clock_in_at > $5)`,
		guardID, siteID, now.Add(window), now.Add(-window), now.Add(-24*time.Hour)).Scan(&on)
	if err != nil {
		return false, fmt.Errorf("OnDuty: %w", err)
	}
	return on, nil
}

// afterDeactivation (SQL) is how far past a deactivation a planned shift still
// counts: back-to-back, split and same-day shifts elsewhere (D-110).
const afterDeactivation = `interval '24 hours'`

// onShift is the SQL for "guard (an expression) was on a shift at the site at
// time t": inside a shift's clock window and not clocked out before t, or
// clocked in within the day before t and not clocked out before it. Without a
// clock-in, a shift that starts more than afterDeactivation after the guard was
// deactivated does not count. The four parameters starting at $n are
// onShiftArgs.
func onShift(guard string, n int) string {
	p := func(i int) string { return "$" + strconv.Itoa(n+i) }
	site, at, startBy, endAfter := p(0), p(1), p(2), p(3)
	return `(EXISTS (SELECT 1 FROM shifts s WHERE s.guard_id = ` + guard + ` AND s.site_id = ` + site + `
			AND s.start_time <= ` + startBy + ` AND s.end_time > ` + endAfter + `
			AND s.start_time <= COALESCE((SELECT d.deactivated_at FROM guards d WHERE d.id = ` + guard + `)
				+ ` + afterDeactivation + `, 'infinity')
			AND NOT EXISTS (SELECT 1 FROM attendance_records a WHERE a.shift_id = s.id AND a.clock_out_at < ` + at + `))
		OR EXISTS (SELECT 1 FROM attendance_records a WHERE a.guard_id = ` + guard + ` AND a.site_id = ` + site + `
			AND a.clock_in_at <= ` + at + ` AND a.clock_in_at > ` + at + `::timestamptz - interval '24 hours'
			AND (a.clock_out_at IS NULL OR a.clock_out_at >= ` + at + `)))`
}

func onShiftArgs(siteID string, at time.Time, window time.Duration) []any {
	return []any{siteID, at, at.Add(window), at.Add(-window)}
}

// OnShiftAt reports whether the guard was on a shift at the site at that time
// (see onShift). It decides what a deactivated guard may still send, so unlike
// OnDuty it can look back and counts anyone still clocked in.
func OnShiftAt(ctx context.Context, db DBTX, guardID, siteID string, at time.Time, window time.Duration) (bool, error) {
	var on bool
	err := db.QueryRow(ctx, `SELECT `+onShift("$1::uuid", 2),
		append([]any{guardID}, onShiftArgs(siteID, at, window)...)...).Scan(&on)
	if err != nil {
		return false, fmt.Errorf("OnShiftAt: %w", err)
	}
	return on, nil
}
