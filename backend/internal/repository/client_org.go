package repository

import (
	"context"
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
