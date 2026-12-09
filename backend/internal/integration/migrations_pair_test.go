//go:build integration

package integration

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/securepatrol/backend/internal/db"
)

// TestMigrationPair enforces D-116: every migration ships a reversible .down.sql
// and the whole stack is up -> down -> up idempotent against embedded Postgres 16.
// Catches a .down.sql that drops state the next .up.sql needs (the host-agent
// Rolling_Back transition relies on this invariant), and schema drift between a
// fresh up and an up-after-down.
//
// Runs on a dedicated database (migpair) so it does not disturb the shared
// TestMain embedded Postgres state.
func TestMigrationPair(t *testing.T) {
	const dbName = "migpair"
	const migrationsPath = "../../migrations"

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	adminPool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("admin connect: %v", err)
	}
	defer adminPool.Close()

	if _, err := adminPool.Exec(ctx, "DROP DATABASE IF EXISTS "+dbName+" WITH (FORCE)"); err != nil {
		t.Fatalf("drop pre-existing %s: %v", dbName, err)
	}
	if _, err := adminPool.Exec(ctx, "CREATE DATABASE "+dbName); err != nil {
		t.Fatalf("create %s: %v", dbName, err)
	}
	t.Cleanup(func() {
		_, _ = adminPool.Exec(context.Background(), "DROP DATABASE IF EXISTS "+dbName+" WITH (FORCE)")
	})

	targetDSN := strings.Replace(dsn, "/postgres?", "/"+dbName+"?", 1)

	// Pass 1: fresh up.
	if err := db.RunMigrations(targetDSN, migrationsPath); err != nil {
		t.Fatalf("pass 1 (fresh up) failed: %v", err)
	}
	schemaA, err := schemaFingerprint(ctx, targetDSN)
	if err != nil {
		t.Fatalf("fingerprint after pass 1: %v", err)
	}

	// Full down: applies every .down.sql in reverse. If a sibling .down.sql is
	// missing, migrate.New -> Down surfaces it here (ErrLocked / source error).
	m, err := migrate.New("file://"+migrationsPath, targetDSN)
	if err != nil {
		t.Fatalf("migrate.New (down): %v", err)
	}
	downErr := m.Down()
	srcErr, dbErr := m.Close()
	if downErr != nil && downErr != migrate.ErrNoChange {
		t.Fatalf("down (reversing every .down.sql): %v", downErr)
	}
	if srcErr != nil {
		t.Fatalf("down close (source): %v", srcErr)
	}
	if dbErr != nil {
		t.Fatalf("down close (database): %v", dbErr)
	}

	// Pass 2: up again. If a .down.sql dropped something the next .up.sql
	// expects, this fails here.
	if err := db.RunMigrations(targetDSN, migrationsPath); err != nil {
		t.Fatalf("pass 2 (up after down) failed: %v", err)
	}
	schemaB, err := schemaFingerprint(ctx, targetDSN)
	if err != nil {
		t.Fatalf("fingerprint after pass 2: %v", err)
	}

	if schemaA != schemaB {
		_ = os.WriteFile("schema-fresh-up.txt", []byte(schemaA), 0o644)
		_ = os.WriteFile("schema-up-down-up.txt", []byte(schemaB), 0o644)
		t.Fatalf("schema drift: fresh-up and up->down->up are not byte-equal; see schema-fresh-up.txt and schema-up-down-up.txt in the test working directory")
	}
}

// schemaFingerprint dumps the public schema (columns, constraints, indexes,
// functions, triggers, views, sequences) as a deterministic text blob.
// Byte equality of two fingerprints is the "pg_dump --schema-only equal" rule
// the D-116 note prescribes, without needing a pg_dump binary on PATH.
func schemaFingerprint(ctx context.Context, targetDSN string) (string, error) {
	pool, err := pgxpool.New(ctx, targetDSN)
	if err != nil {
		return "", err
	}
	defer pool.Close()

	queries := []struct {
		name string
		sql  string
	}{
		{"columns", `
			SELECT c.table_name
			  || ' . ' || c.column_name
			  || ' :: ' || c.data_type
			  || coalesce(' len=' || c.character_maximum_length::text, '')
			  || coalesce(' prec=' || c.numeric_precision::text || ',' || c.numeric_scale::text, '')
			  || ' null=' || c.is_nullable
			  || ' default=' || coalesce(c.column_default, '<none>')
			FROM information_schema.columns c
			WHERE c.table_schema = 'public'
			ORDER BY c.table_name, c.ordinal_position`},
		{"constraints", `
			SELECT coalesce(cl.relname, '<domain>') || ' :: ' || con.conname
			  || ' :: ' || pg_get_constraintdef(con.oid)
			FROM pg_constraint con
			LEFT JOIN pg_class cl ON cl.oid = con.conrelid
			JOIN pg_namespace n ON n.oid = con.connamespace
			WHERE n.nspname = 'public'
			ORDER BY coalesce(cl.relname, '<domain>'), con.conname`},
		{"indexes", `
			SELECT tablename || ' :: ' || indexname || ' :: ' || indexdef
			FROM pg_indexes
			WHERE schemaname = 'public'
			ORDER BY tablename, indexname`},
		{"functions", `
			SELECT p.proname || '(' || pg_get_function_identity_arguments(p.oid) || ')'
			  || ' :: ' || pg_get_functiondef(p.oid)
			FROM pg_proc p
			JOIN pg_namespace n ON n.oid = p.pronamespace
			WHERE n.nspname = 'public'
			ORDER BY 1`},
		{"triggers", `
			SELECT c.relname || ' :: ' || t.tgname || ' :: ' || pg_get_triggerdef(t.oid)
			FROM pg_trigger t
			JOIN pg_class c ON c.oid = t.tgrelid
			JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = 'public' AND NOT t.tgisinternal
			ORDER BY c.relname, t.tgname`},
		{"views", `
			SELECT table_name || ' :: ' || view_definition
			FROM information_schema.views
			WHERE table_schema = 'public'
			ORDER BY table_name`},
		{"sequences", `
			SELECT sequence_name || ' :: ' || data_type
			  || ' start=' || start_value
			  || ' inc=' || increment
			  || ' min=' || minimum_value
			  || ' max=' || maximum_value
			FROM information_schema.sequences
			WHERE sequence_schema = 'public'
			ORDER BY sequence_name`},
	}

	var buf strings.Builder
	for _, q := range queries {
		buf.WriteString("## " + q.name + "\n")
		rows, err := pool.Query(ctx, q.sql)
		if err != nil {
			return "", err
		}
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				rows.Close()
				return "", err
			}
			buf.WriteString(line + "\n")
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return "", err
		}
	}
	return buf.String(), nil
}
