//go:build integration

package integration

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/securepatrol/backend/internal/chainproof"
	"github.com/securepatrol/backend/internal/db"
	"github.com/securepatrol/backend/internal/model"
	"github.com/securepatrol/backend/internal/proofpack"
	"github.com/securepatrol/backend/internal/repository"
	"github.com/securepatrol/backend/internal/signer"
)

// Migration 017 (TAQ-25) up and down on data: chain tables, signed heads and
// records stay byte-identical, an export saved before still verifies, a new one
// verifies, and the proof pack says the same about the chain.

// evidenceTables are everything hashed or signed.
var evidenceTables = []string{"record_chain", "record_chain_heads", "signed_heads", "keyring",
	"attendance_records", "checkpoint_scans", "incidents", "incident_amendments"}

func snapshot(t *testing.T, pool *pgxpool.Pool) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, table := range evidenceTables {
		var s string
		if err := pool.QueryRow(context.Background(), // #nosec G202 -- fixed table names
			`SELECT coalesce(string_agg(r::text, E'\n' ORDER BY r::text), '') FROM `+table+` r`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		out[table] = s
	}
	return out
}

func TestClientOrgMigrationKeepsEvidenceVerifiable(t *testing.T) {
	ctx := context.Background()
	admin := chainPool(t)
	ownerExec(t, admin, `DROP DATABASE IF EXISTS client_mig`, `CREATE DATABASE client_mig`)
	migDSN := strings.Replace(dsn, "/postgres?", "/client_mig?", 1)
	m, err := migrate.New("file://../../migrations", migDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.Migrate(16); err != nil {
		t.Fatal(err)
	}
	pool, err := db.New(ctx, migDSN, db.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	// Records of every kind, signed, and a bundle as a client keeps it.
	s, _ := seedAllKinds(t, pool, "evidence")
	signerPool, err := db.New(ctx, strings.Replace(migDSN, "postgres:postgres@", "sp_signer:sp_signer-pw@", 1), db.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer signerPool.Close()
	key := newKey(t)
	sg, err := signer.New(signerPool, key, stateFile(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := sg.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	signDue := func() {
		t.Helper()
		if _, err := sg.SignSite(ctx, s.site, signer.ReasonOnDemand); err != nil {
			t.Fatal(err)
		}
	}
	signDue()
	verify := func(raw []byte, what string) {
		t.Helper()
		b, err := chainproof.Read(raw)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		res := chainproof.Verify(b, chainproof.Options{Pins: []string{pubID(key)}, MaxAge: 26 * time.Hour, NoRangeCheck: true})
		if res.Status != chainproof.StatusValid {
			t.Fatalf("%s does not verify: %+v", what, res)
		}
	}
	export := func() []byte {
		t.Helper()
		from, to := wideRange()
		b, err := exportOf(t, pool, s.site, from, to, 1_000_000)
		if err != nil {
			t.Fatal(err)
		}
		_, raw := offline(t, b)
		return raw
	}
	pack := func() proofpack.Chain {
		t.Helper()
		b, err := exportOf(t, pool, s.site, nextMonthStart().AddDate(0, -1, 0), nextMonthStart(), 1_000_000)
		if err != nil {
			t.Fatal(err)
		}
		realm := "chain"
		d, err := proofpack.Collect(ctx, pool, &model.Site{ID: s.site, Name: "evidence", KeycloakRealm: &realm, Timezone: "UTC"},
			thisMonth(), b, time.Now(), pubID(key))
		if err != nil {
			t.Fatal(err)
		}
		return d.Chain
	}
	kept := export()
	verify(kept, "the bundle before the migration")
	before := snapshot(t, pool)
	packBefore := pack()
	// The month is still running, so its status is "unsigned tail"; what matters
	// is that the migration changes nothing the pack says about the chain.
	if packBefore.Head == nil || packBefore.Entries == 0 {
		t.Fatalf("proof pack before = %+v", packBefore)
	}

	check := func(stage string) {
		t.Helper()
		if after := snapshot(t, pool); !reflect.DeepEqual(before, after) {
			t.Fatalf("%s: a hashed or signed table changed", stage)
		}
		if br, err := repository.FirstChainBreak(ctx, pool, s.site); err != nil || br != nil {
			t.Fatalf("%s: chain break %+v %v", stage, br, err)
		}
		wantHeadsOK(t, pool, s.site, pubID(key))
		verify(kept, stage+": the bundle saved before")
		verify(export(), stage+": a new export")
		if got := pack(); !reflect.DeepEqual(got, packBefore) {
			t.Fatalf("%s: proof pack = %+v", stage, got)
		}
	}

	if err := m.Migrate(17); err != nil {
		t.Fatal(err)
	}
	check("after 017")

	// Group the site, as the API does, then take 017 away again.
	ownerExec(t, pool,
		`INSERT INTO client_orgs (id, name) VALUES ('22222222-2222-2222-2222-222222222222', 'Acme')`,
		`UPDATE sites SET client_org_id = '22222222-2222-2222-2222-222222222222' WHERE id = '`+s.site+`'`)
	check("grouped")
	// The runtime role the API runs as may use the new table.
	var canUse bool
	if err := pool.QueryRow(ctx, `SELECT has_table_privilege('sp_runtime', 'client_orgs', 'SELECT, INSERT, UPDATE')`).Scan(&canUse); err != nil || !canUse {
		t.Fatalf("sp_runtime on client_orgs = %v %v", canUse, err)
	}

	if err := m.Migrate(16); err != nil {
		t.Fatal(err)
	}
	check("after the down script")
	var left int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = 'public' AND (table_name = 'client_orgs' OR column_name IN ('client_org_id', 'all_client_sites'))`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("the down script left %d columns (%v)", left, err)
	}
	if err := m.Migrate(17); err != nil {
		t.Fatal(err)
	}
	check("up again")
}
