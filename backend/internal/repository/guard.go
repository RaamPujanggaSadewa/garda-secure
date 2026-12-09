package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/securepatrol/backend/internal/model"
)

const guardColumns = `id, keycloak_user_id, name, employee_id, site_id, role, pin_hash, status, created_at, updated_at,
	pin_failed_attempts, pin_locked_until`

// guardSelect is guardColumns of a guards row named alias, followed by the
// guard's extra sites.
func guardSelect(alias string) string {
	return prefixed(alias, guardColumns) +
		`, ARRAY(SELECT gs.site_id::text FROM guard_sites gs WHERE gs.guard_id = ` + alias + `.id AND gs.ended_at IS NULL ORDER BY gs.site_id)`
}

// worksAt is the SQL for "guard g works at the site in parameter n".
func worksAt(n string) string {
	return `(g.site_id = ` + n + ` OR EXISTS (SELECT 1 FROM guard_sites p WHERE p.guard_id = g.id AND p.site_id = ` + n + ` AND p.ended_at IS NULL))`
}

func scanGuard(row pgx.Row) (model.Guard, error) {
	var g model.Guard
	var extra []string
	err := row.Scan(&g.ID, &g.KeycloakUserID, &g.Name, &g.EmployeeID, &g.SiteID,
		&g.Role, &g.PinHash, &g.Status, &g.CreatedAt, &g.UpdatedAt, &g.PinFailedAttempts, &g.PinLockedUntil, &extra)
	if g.SiteID != nil {
		g.SiteIDs = append([]string{*g.SiteID}, extra...)
	}
	g.HasPin = g.PinHash != nil && *g.PinHash != ""
	return g, err
}

func scanGuardRows(rows pgx.Rows) (model.Guard, error) { return scanGuard(rows) }

// ListGuardsBySite returns the guards who work at a site.
func ListGuardsBySite(ctx context.Context, db DBTX, siteID string) ([]model.Guard, error) {
	rows, err := db.Query(ctx,
		`SELECT `+guardSelect("g")+` FROM guards g WHERE `+worksAt("$1")+` ORDER BY g.name`, siteID)
	if err != nil {
		return nil, fmt.Errorf("ListGuardsBySite: %w", err)
	}
	return collect(rows, scanGuardRows)
}

// ListGuards returns the guards who work at a site in a web caller's scope.
func ListGuards(ctx context.Context, db DBTX, scope model.Scope) ([]model.Guard, error) {
	rows, err := db.Query(ctx, `
		SELECT `+guardSelect("g")+`
		FROM guards g
		WHERE EXISTS (SELECT 1 FROM sites s
		  WHERE s.keycloak_realm IS NOT NULL AND ($4 OR s.keycloak_realm = $1) AND (NOT $2 OR s.id = ANY($3::uuid[]))
		    AND (s.id = g.site_id OR EXISTS (SELECT 1 FROM guard_sites p WHERE p.guard_id = g.id AND p.site_id = s.id AND p.ended_at IS NULL)))
		ORDER BY g.name`, scope.Realm, scope.Limited, scope.Sites, scope.AllRealms)
	if err != nil {
		return nil, fmt.Errorf("ListGuards: %w", err)
	}
	return collect(rows, scanGuardRows)
}

// GetGuard retrieves a guard by ID.
func GetGuard(ctx context.Context, db DBTX, id string) (*model.Guard, error) {
	g, err := scanGuard(db.QueryRow(ctx, `SELECT `+guardSelect("guards")+` FROM guards WHERE id = $1`, id))
	if err != nil {
		return nil, mapNoRows(err)
	}
	return &g, nil
}

// CreateGuard inserts a new guard.
func CreateGuard(ctx context.Context, db DBTX, g model.Guard) (*model.Guard, error) {
	out, err := scanGuard(db.QueryRow(ctx, `
		INSERT INTO guards (keycloak_user_id, name, employee_id, site_id, role, status)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING `+guardSelect("guards"),
		g.KeycloakUserID, g.Name, g.EmployeeID, g.SiteID, g.Role, g.Status))
	if err != nil {
		return nil, fmt.Errorf("CreateGuard: %w", err)
	}
	return &out, nil
}

// UpdateGuard replaces the editable fields of a guard.
func UpdateGuard(ctx context.Context, db DBTX, g model.Guard) (*model.Guard, error) {
	out, err := scanGuard(db.QueryRow(ctx, `
		UPDATE guards
		SET name = $2, employee_id = $3, site_id = $4, role = $5, status = $6,
		    keycloak_user_id = $7, updated_at = now()
		WHERE id = $1
		RETURNING `+guardSelect("guards"),
		g.ID, g.Name, g.EmployeeID, g.SiteID, g.Role, g.Status, g.KeycloakUserID))
	if err != nil {
		return nil, mapNoRows(err)
	}
	return &out, nil
}

// EmployeeIDTaken reports whether another guard of a realm's sites already
// uses employeeID (employee IDs are unique per client, BE-S10).
func EmployeeIDTaken(ctx context.Context, db DBTX, realm, employeeID, exceptGuardID string) (bool, error) {
	var taken bool
	err := db.QueryRow(ctx, `
		SELECT EXISTS (
		  SELECT 1 FROM guards g JOIN sites s ON s.id = g.site_id
		  WHERE s.keycloak_realm = $1 AND g.employee_id = $2 AND g.id::text <> $3)`,
		realm, employeeID, exceptGuardID).Scan(&taken)
	if err != nil {
		return false, fmt.Errorf("EmployeeIDTaken: %w", err)
	}
	return taken, nil
}

// SetGuardPinHash stores a new bcrypt PIN hash for a guard and clears any
// PIN lockout.
func SetGuardPinHash(ctx context.Context, db DBTX, id, hash string) error {
	tag, err := db.Exec(ctx, `
		UPDATE guards SET pin_hash = $2, pin_failed_attempts = 0, pin_locked_until = NULL, updated_at = now()
		WHERE id = $1`, id, hash)
	if err != nil {
		return fmt.Errorf("SetGuardPinHash: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ListRoster returns the active guards of a site with their PIN hashes, for
// offline PIN verification on the site's tablets. A deactivated guard on a
// shift there now stays listed without a PIN hash: no sign-in, but the lock
// screen keeps their SOS button.
func ListRoster(ctx context.Context, db DBTX, siteID string, now time.Time, window time.Duration) ([]model.RosterGuard, error) {
	rows, err := db.Query(ctx, `
		SELECT g.id, g.name, g.employee_id, g.role, CASE WHEN g.status = 'active' THEN g.pin_hash END
		FROM guards g
		WHERE `+worksAt("$1")+` AND (g.status = 'active' OR `+onShift("g.id", 1)+`)
		ORDER BY g.name`, onShiftArgs(siteID, now, window)...)
	if err != nil {
		return nil, fmt.Errorf("ListRoster: %w", err)
	}
	return collect(rows, func(r pgx.Rows) (model.RosterGuard, error) {
		var g model.RosterGuard
		err := r.Scan(&g.ID, &g.Name, &g.EmployeeID, &g.Role, &g.PinHash)
		return g, err
	})
}

// GetGuardForUpdate loads a guard and locks its row for the transaction
// (serialises server PIN checks of one guard).
func GetGuardForUpdate(ctx context.Context, db DBTX, id string) (*model.Guard, error) {
	g, err := scanGuard(db.QueryRow(ctx, `SELECT `+guardSelect("guards")+` FROM guards WHERE id = $1 FOR UPDATE`, id))
	if err != nil {
		return nil, mapNoRows(err)
	}
	return &g, nil
}

// SetGuardPinFailures stores the consecutive wrong-PIN count and lockout of
// a guard (0 / nil after a successful check).
func SetGuardPinFailures(ctx context.Context, db DBTX, id string, attempts int, lockedUntil *time.Time) error {
	_, err := db.Exec(ctx,
		`UPDATE guards SET pin_failed_attempts = $2, pin_locked_until = $3 WHERE id = $1`, id, attempts, lockedUntil)
	if err != nil {
		return fmt.Errorf("SetGuardPinFailures: %w", err)
	}
	return nil
}

// LockGuard loads a guard and holds their placements still for the
// transaction: roster writers share the lock, a change of sites excludes them.
// Neither blocks inserts that only reference the guard.
func LockGuard(ctx context.Context, db DBTX, id string, change bool) (*model.Guard, error) {
	lock := " FOR SHARE"
	if change {
		lock = " FOR NO KEY UPDATE"
	}
	if _, err := db.Exec(ctx, `SELECT 1 FROM guards WHERE id = $1`+lock, id); err != nil {
		return nil, fmt.Errorf("LockGuard: %w", err)
	}
	// A second statement, so it sees what the previous holder committed.
	return GetGuard(ctx, db, id)
}

// SetGuardSites makes extra the guard's placements among the sites in view;
// placements elsewhere are left alone. The home site is never stored.
func SetGuardSites(ctx context.Context, db DBTX, guardID string, extra, view []string) error {
	if _, err := db.Exec(ctx, `UPDATE guard_sites SET ended_at = now()
		WHERE guard_id = $1 AND ended_at IS NULL AND site_id = ANY($3::uuid[]) AND NOT site_id = ANY($2::uuid[])`,
		guardID, extra, view); err != nil {
		return fmt.Errorf("SetGuardSites end: %w", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO guard_sites (guard_id, site_id)
		SELECT g.id, e.site_id FROM guards g, unnest($2::uuid[]) AS e(site_id)
		WHERE g.id = $1 AND e.site_id IS DISTINCT FROM g.site_id
		ON CONFLICT (guard_id, site_id) DO UPDATE SET ended_at = NULL`, guardID, extra); err != nil {
		return fmt.Errorf("SetGuardSites insert: %w", err)
	}
	return nil
}

// EndPlacements records that the guard no longer works at these sites (a
// removed placement or a former home), for what their tablets still send.
func EndPlacements(ctx context.Context, db DBTX, guardID string, sites []string) error {
	if _, err := db.Exec(ctx, `INSERT INTO guard_sites (guard_id, site_id, ended_at)
		SELECT $1, e.site_id, now() FROM unnest($2::uuid[]) AS e(site_id)
		ON CONFLICT (guard_id, site_id) DO UPDATE SET ended_at = now()`, guardID, sites); err != nil {
		return fmt.Errorf("EndPlacements: %w", err)
	}
	return nil
}

// WorkedAt reports whether the guard was ever placed at the site or had their
// home there before.
func WorkedAt(ctx context.Context, db DBTX, guardID, siteID string) (bool, error) {
	var ok bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM guard_sites WHERE guard_id = $1 AND site_id = $2)`,
		guardID, siteID).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("WorkedAt: %w", err)
	}
	return ok, nil
}

// DropHomePlacement removes a placement that became the home site.
func DropHomePlacement(ctx context.Context, db DBTX, guardID string) error {
	if _, err := db.Exec(ctx, `DELETE FROM guard_sites p USING guards g
		WHERE p.guard_id = $1 AND g.id = p.guard_id AND p.site_id = g.site_id`, guardID); err != nil {
		return fmt.Errorf("DropHomePlacement: %w", err)
	}
	return nil
}
