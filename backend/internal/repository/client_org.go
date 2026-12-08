package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/securepatrol/backend/internal/model"
)

// Client companies (TAQ-25).

const clientColumns = `id, name, home_realm, active, created_at,
	(SELECT count(*) FROM sites s WHERE s.client_org_id = client_orgs.id)`

func scanClient(row pgx.Row) (model.ClientOrg, error) {
	var c model.ClientOrg
	err := row.Scan(&c.ID, &c.Name, &c.HomeRealm, &c.Active, &c.CreatedAt, &c.SiteCount)
	return c, err
}

// VendorRealm returns the configured vendor realm, or "" when it must count as
// unset: a client company has it as its own realm, so treating it as the
// vendor's would give that client's staff every site.
func VendorRealm(ctx context.Context, db DBTX, configured string) (string, error) {
	if configured == "" {
		return "", nil
	}
	var clients bool
	if err := db.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM client_orgs WHERE home_realm = $1)`, configured).Scan(&clients); err != nil {
		return "", fmt.Errorf("VendorRealm: %w", err)
	}
	if clients {
		return "", nil
	}
	return configured, nil
}

// ClientSiteIDs are the sites of an active client in a realm. belongs says the
// client is that realm's: it has a site there, the realm is its own, or it has
// none and the realm is the vendor's. Both are empty for an unknown or inactive
// client.
func ClientSiteIDs(ctx context.Context, db DBTX, clientID, realm, vendorRealm string) (ids []string, belongs bool, err error) {
	err = db.QueryRow(ctx, `
		SELECT coalesce(array_agg(s.id::text) FILTER (WHERE s.id IS NOT NULL), '{}'),
		       coalesce(bool_or(s.id IS NOT NULL OR c.home_realm = $2 OR (c.home_realm IS NULL AND $2 = $3
		           AND NOT EXISTS (SELECT 1 FROM client_orgs h WHERE h.home_realm = $2))), false)
		FROM client_orgs c LEFT JOIN sites s ON s.client_org_id = c.id AND s.keycloak_realm = $2
		WHERE c.id = $1 AND c.active`, clientID, realm, vendorRealm).Scan(&ids, &belongs)
	if err != nil {
		return nil, false, fmt.Errorf("ClientSiteIDs: %w", err)
	}
	return ids, belongs, nil
}

// RealmReaderSites is what a client-readonly user of a realm other than the
// vendor's may see: the sites without a client or of the realm's own client.
// filtered is false when that is every site of the realm; closed when the
// realm's own client is inactive.
func RealmReaderSites(ctx context.Context, db DBTX, realm string) (ids []string, filtered, closed bool, err error) {
	err = db.QueryRow(ctx, `
		WITH home AS (SELECT id, active FROM client_orgs WHERE home_realm = $1)
		SELECT coalesce(array_agg(s.id::text) FILTER (WHERE s.client_org_id IS NULL OR s.client_org_id = (SELECT id FROM home)), '{}'),
		       count(*) FILTER (WHERE s.client_org_id IS DISTINCT FROM (SELECT id FROM home) AND s.client_org_id IS NOT NULL) > 0,
		       EXISTS (SELECT 1 FROM home WHERE NOT active)
		FROM sites s WHERE s.keycloak_realm = $1`, realm).Scan(&ids, &filtered, &closed)
	if err != nil {
		return nil, false, false, fmt.Errorf("RealmReaderSites: %w", err)
	}
	return ids, filtered, closed, nil
}

// LockClient reads a client FOR SHARE, or FOR UPDATE to change its state, so a
// site cannot be opened while the client is being deactivated.
func LockClient(ctx context.Context, tx pgx.Tx, id string, forUpdate bool) (active bool, err error) {
	lock := " FOR SHARE"
	if forUpdate {
		lock = " FOR UPDATE"
	}
	err = tx.QueryRow(ctx, `SELECT active FROM client_orgs WHERE id = $1`+lock, id).Scan(&active)
	return active, mapNoRows(err)
}

// SiteClientInactive reports whether the site belongs to an inactive client. It
// holds the client row FOR SHARE, so the answer stays until the transaction ends.
func SiteClientInactive(ctx context.Context, tx pgx.Tx, siteID string) (bool, error) {
	var active bool
	err := tx.QueryRow(ctx, `SELECT c.active FROM sites s JOIN client_orgs c ON c.id = s.client_org_id
		WHERE s.id = $1 FOR SHARE OF c`, siteID).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // no client
	}
	if err != nil {
		return false, fmt.Errorf("SiteClientInactive: %w", err)
	}
	return !active, nil
}

// CountActiveClientSites counts the sites of a client that are not deactivated.
func CountActiveClientSites(ctx context.Context, db DBTX, clientID string) (int, error) {
	var n int
	err := db.QueryRow(ctx, `SELECT count(*) FROM sites WHERE client_org_id = $1 AND active`, clientID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("CountActiveClientSites: %w", err)
	}
	return n, nil
}

// CountClientWork counts the active tablets and future shifts at any site of a
// client. A deactivated site can still hold both.
func CountClientWork(ctx context.Context, db DBTX, clientID string) (devices, shifts int, err error) {
	err = db.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM devices d JOIN sites s ON s.id = d.site_id WHERE s.client_org_id = $1 AND d.status = 'active'),
		(SELECT count(*) FROM shifts h JOIN sites s ON s.id = h.site_id WHERE s.client_org_id = $1 AND h.start_time > now())`,
		clientID).Scan(&devices, &shifts)
	if err != nil {
		return 0, 0, fmt.Errorf("CountClientWork: %w", err)
	}
	return devices, shifts, nil
}

// SetClientActive activates or deactivates a client.
func SetClientActive(ctx context.Context, db DBTX, id string, active bool) error {
	if _, err := db.Exec(ctx, `UPDATE client_orgs SET active = $2 WHERE id = $1`, id, active); err != nil {
		return fmt.Errorf("SetClientActive: %w", err)
	}
	return nil
}

// ListClients returns every client company by name.
func ListClients(ctx context.Context, db DBTX) ([]model.ClientOrg, error) {
	rows, err := db.Query(ctx, `SELECT `+clientColumns+` FROM client_orgs ORDER BY lower(name)`)
	if err != nil {
		return nil, fmt.Errorf("ListClients: %w", err)
	}
	return collect(rows, func(r pgx.Rows) (model.ClientOrg, error) { return scanClient(r) })
}

// GetClient retrieves a client company by ID.
func GetClient(ctx context.Context, db DBTX, id string) (*model.ClientOrg, error) {
	c, err := scanClient(db.QueryRow(ctx, `SELECT `+clientColumns+` FROM client_orgs WHERE id = $1`, id))
	if err != nil {
		return nil, mapNoRows(err)
	}
	return &c, nil
}

// HomeClientID is the client whose own realm this is, nil when there is none.
func HomeClientID(ctx context.Context, db DBTX, realm string) (*string, error) {
	var id *string
	if err := db.QueryRow(ctx,
		`SELECT (SELECT id::text FROM client_orgs WHERE home_realm = $1)`, realm).Scan(&id); err != nil {
		return nil, fmt.Errorf("HomeClientID: %w", err)
	}
	return id, nil
}

// ClientNameTaken reports whether another client already has the name.
func ClientNameTaken(ctx context.Context, db DBTX, name, exceptID string) (bool, error) {
	var taken bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM client_orgs
		WHERE lower(name) = lower($1) AND id::text <> $2)`, name, exceptID).Scan(&taken)
	if err != nil {
		return false, fmt.Errorf("ClientNameTaken: %w", err)
	}
	return taken, nil
}

// CreateClient inserts a client company.
func CreateClient(ctx context.Context, db DBTX, id, name string, homeRealm *string) error {
	if _, err := db.Exec(ctx,
		`INSERT INTO client_orgs (id, name, home_realm) VALUES ($1, $2, $3)`, id, name, homeRealm); err != nil {
		return fmt.Errorf("CreateClient: %w", err)
	}
	return nil
}

// RenameClient changes the name; the home realm never changes.
func RenameClient(ctx context.Context, db DBTX, id, name string) error {
	if _, err := db.Exec(ctx, `UPDATE client_orgs SET name = $2 WHERE id = $1`, id, name); err != nil {
		return fmt.Errorf("RenameClient: %w", err)
	}
	return nil
}

// AssignRealmSites gives the client every site of the realm that has none.
func AssignRealmSites(ctx context.Context, db DBTX, clientID, realm string) error {
	if _, err := db.Exec(ctx,
		`UPDATE sites SET client_org_id = $1 WHERE keycloak_realm = $2 AND client_org_id IS NULL`,
		clientID, realm); err != nil {
		return fmt.Errorf("AssignRealmSites: %w", err)
	}
	return nil
}

// RealmGrouping describes the sites of a realm before it becomes a client's own
// realm: how many have no client, their distinct client_id texts (two customers
// in one realm must be noticed), and whether any already has a client.
type RealmGrouping struct {
	SiteCount int      `json:"site_count"`
	ClientIDs []string `json:"client_ids"`
	Assigned  bool     `json:"-"`
}

// GetRealmGrouping reads the RealmGrouping of a realm.
func GetRealmGrouping(ctx context.Context, db DBTX, realm string) (*RealmGrouping, error) {
	g := &RealmGrouping{}
	err := db.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE client_org_id IS NULL),
		       coalesce(array_agg(DISTINCT client_id) FILTER (WHERE client_org_id IS NULL AND client_id <> ''), '{}'),
		       count(client_org_id) > 0
		FROM sites WHERE keycloak_realm = $1`, realm).Scan(&g.SiteCount, &g.ClientIDs, &g.Assigned)
	if err != nil {
		return nil, fmt.Errorf("GetRealmGrouping: %w", err)
	}
	return g, nil
}

// LockSite takes the site row FOR UPDATE: new rows referencing the site wait for
// the transaction, so SiteHasRecords stays true or false until it ends.
func LockSite(ctx context.Context, tx pgx.Tx, id string) (*model.Site, error) {
	s, err := scanSite(tx.QueryRow(ctx, `SELECT `+siteColumns+` FROM sites WHERE id = $1 FOR UPDATE`, id))
	if err != nil {
		return nil, mapNoRows(err)
	}
	return &s, nil
}

// SiteHasRecords reports whether any table with a site_id column has a row of
// the site. The tables are read from the catalog, so a new one counts at once.
func SiteHasRecords(ctx context.Context, db DBTX, siteID string) (bool, error) {
	rows, err := db.Query(ctx, `SELECT table_name::text FROM information_schema.columns
		WHERE table_schema = current_schema() AND column_name = 'site_id'`)
	if err != nil {
		return false, fmt.Errorf("SiteHasRecords: %w", err)
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return false, fmt.Errorf("SiteHasRecords: %w", err)
	}
	for _, table := range tables {
		var used bool
		// #nosec G202 -- the identifier is quoted and comes from the catalog
		q := `SELECT EXISTS (SELECT 1 FROM ` + pgx.Identifier{table}.Sanitize() + ` WHERE site_id = $1)`
		if table == "guard_sites" { // an ended placement is not a record of the site
			q = `SELECT EXISTS (SELECT 1 FROM guard_sites WHERE site_id = $1 AND ended_at IS NULL)`
		}
		if err := db.QueryRow(ctx, q, siteID).Scan(&used); err != nil {
			return false, fmt.Errorf("SiteHasRecords %s: %w", table, err)
		}
		if used {
			return true, nil
		}
	}
	return false, nil
}

// SetSiteClient writes the client of a site.
func SetSiteClient(ctx context.Context, db DBTX, siteID string, clientID *string) (*model.Site, error) {
	s, err := scanSite(db.QueryRow(ctx,
		`UPDATE sites SET client_org_id = $2 WHERE id = $1 RETURNING `+siteColumns, siteID, clientID))
	if err != nil {
		return nil, mapNoRows(err)
	}
	return &s, nil
}

// TenancyProblems lists stored data that breaks the client-company rules, which
// happens when VENDOR_REALM or KEYCLOAK_REALMS changed after it was written.
func TenancyProblems(ctx context.Context, db DBTX, vendor string, realms []string) ([]string, error) {
	rows, err := db.Query(ctx, `
		SELECT format('VENDOR_REALM %s is the own realm of client %s: client companies are off', $1::text, name)
		  FROM client_orgs WHERE home_realm = $1
		UNION ALL
		SELECT format('active client %s has home realm %s, which is not in KEYCLOAK_REALMS', name, home_realm)
		  FROM client_orgs WHERE active AND home_realm <> ALL($2::text[])
		UNION ALL
		SELECT format('site %s of client %s is in realm %s, not in %s', s.id, c.name, coalesce(s.keycloak_realm, '(none)'),
		              coalesce(c.home_realm, nullif($1::text, ''), 'the vendor realm (VENDOR_REALM is empty)'))
		  FROM sites s JOIN client_orgs c ON c.id = s.client_org_id
		 WHERE s.keycloak_realm IS DISTINCT FROM coalesce(c.home_realm, $1::text)
		ORDER BY 1`, vendor, realms)
	if err != nil {
		return nil, fmt.Errorf("TenancyProblems: %w", err)
	}
	return collect(rows, func(r pgx.Rows) (string, error) {
		var s string
		return s, r.Scan(&s)
	})
}
