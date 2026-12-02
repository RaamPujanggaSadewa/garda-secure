//go:build integration

package integration

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/securepatrol/backend/internal/db"
	"github.com/securepatrol/backend/internal/repository"
	"github.com/securepatrol/backend/internal/signer"
)

// Signed chain heads (TAQ-56, D-071): the signer anchors each site's head
// outside the app, so a past rewritten and re-chained afterwards is detected.

func rolePool(t *testing.T, user string) *pgxpool.Pool {
	t.Helper()
	u := strings.Replace(dsn, "postgres:postgres@", user+":"+user+"-pw@", 1)
	pool, err := db.New(context.Background(), u, db.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func newKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// A signer with its own key, its own role, and a keyring starting from key.
// The keyring is install-wide, so each test gets a fresh one.
func newSigner(t *testing.T) (*signer.Signer, ed25519.PrivateKey) {
	t.Helper()
	resetKeyring(t)
	key := newKey(t)
	s, err := signer.New(rolePool(t, "sp_signer"), key, stateFile(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Bootstrap(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s, key
}

// resetKeyring empties the (append-only) signer tables as the owner, like a fresh install.
func resetKeyring(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	pool := chainPool(t)
	for _, q := range []string{
		`ALTER TABLE signed_heads DISABLE TRIGGER USER`, `ALTER TABLE keyring DISABLE TRIGGER USER`,
		`DELETE FROM signed_heads`, `DELETE FROM keyring`,
		`ALTER TABLE signed_heads ENABLE TRIGGER USER`, `ALTER TABLE keyring ENABLE TRIGGER USER`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
}

func pubID(k ed25519.PrivateKey) string { return signer.KeyID(k.Public().(ed25519.PublicKey)) }

func seedChain(t *testing.T, pool *pgxpool.Pool, name string) (chainSite, string) {
	t.Helper()
	s := chainSeed(t, pool, name)
	s.scan(t, pool)
	inc := s.incident(t, pool)
	s.scan(t, pool)
	return s, inc
}

func wantHeadsOK(t *testing.T, pool *pgxpool.Pool, site string, pins ...string) {
	t.Helper()
	b, err := signer.VerifyHeads(context.Background(), pool, site, pins)
	if err != nil {
		t.Fatal(err)
	}
	if b != nil {
		t.Fatalf("signed heads should verify, got break at seq %d: %s", b.Seq, b.Reason)
	}
}

func TestSignerSignsAndStoresHead(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	s, key := newSigner(t)
	site, _ := seedChain(t, pool, "sig basic")

	h, err := s.SignSite(ctx, site.site, "hourly")
	if err != nil {
		t.Fatal(err)
	}
	if h.Seq != 3 || h.KeyID != pubID(key) {
		t.Fatalf("signed head = seq %d key %s, want seq 3 key %s", h.Seq, h.KeyID, pubID(key))
	}
	var n int
	var hash []byte
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM signed_heads WHERE site_id = $1`, site.site).Scan(&n); err != nil || n != 1 {
		t.Fatalf("stored heads = %d (%v), want 1", n, err)
	}
	_ = pool.QueryRow(ctx, `SELECT entry_hash FROM signed_heads WHERE site_id = $1`, site.site).Scan(&hash)
	var head []byte
	_ = pool.QueryRow(ctx, `SELECT last_hash FROM record_chain_heads WHERE site_id = $1`, site.site).Scan(&head)
	if string(hash) != string(head) {
		t.Fatal("signed entry_hash is not the chain head")
	}
	wantHeadsOK(t, pool, site.site)

	// Signing the same head again is a no-op; a new entry gets a new head.
	again, err := s.SignSite(ctx, site.site, "on_demand")
	if err != nil || again.ID != h.ID {
		t.Fatalf("re-sign of an unchanged head: %v %v, want the existing row", again, err)
	}
	site.scan(t, pool)
	h2, err := s.SignSite(ctx, site.site, "day_end")
	if err != nil || h2.Seq != 4 {
		t.Fatalf("new head: %v %v", h2, err)
	}
	wantHeadsOK(t, pool, site.site)
}

func TestSignerRefusesLowerSeq(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	s, _ := newSigner(t)
	site, _ := seedChain(t, pool, "sig lower")
	if _, err := s.SignSite(ctx, site.site, "hourly"); err != nil {
		t.Fatal(err)
	}
	// The newest entry (and the head) is dropped outside the app.
	dropNewestEntry(t, pool, site.site)
	if _, err := s.SignSite(ctx, site.site, "hourly"); !errors.Is(err, signer.ErrLowerSeq) {
		t.Fatalf("lower head: err = %v, want ErrLowerSeq", err)
	}
	// The table itself refuses a lower seq from the signer role.
	_, err := rolePool(t, "sp_signer").Exec(ctx, `INSERT INTO signed_heads (site_id, seq, entry_hash, signed_at, reason, key_id, signature)
		SELECT site_id, 1, entry_hash, now(), 'hourly', key_id, signature FROM signed_heads WHERE site_id = $1`, site.site)
	if err == nil {
		t.Fatal("signed_heads accepted a lower seq")
	}
}

func dropNewestEntry(t *testing.T, pool *pgxpool.Pool, site string) {
	t.Helper()
	ctx := context.Background()
	for _, q := range []string{
		`ALTER TABLE record_chain DISABLE TRIGGER USER`, `ALTER TABLE record_chain_heads DISABLE TRIGGER USER`,
		`DELETE FROM record_chain WHERE site_id = $1 AND seq = (SELECT max(seq) FROM record_chain WHERE site_id = $1)`,
		`UPDATE record_chain_heads h SET last_seq = c.seq, last_hash = c.entry_hash FROM record_chain c
		  WHERE h.site_id = $1 AND c.site_id = h.site_id AND c.seq = (SELECT max(seq) FROM record_chain WHERE site_id = $1)`,
		`ALTER TABLE record_chain ENABLE TRIGGER USER`, `ALTER TABLE record_chain_heads ENABLE TRIGGER USER`,
	} {
		var args []any
		if strings.Contains(q, "$1") {
			args = []any{site}
		}
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSignerRefusesConflictingHashAtSignedSeq(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	s, _ := newSigner(t)
	site, _ := seedChain(t, pool, "sig conflict")
	h, err := s.SignSite(ctx, site.site, "hourly")
	if err != nil {
		t.Fatal(err)
	}
	// Entry 3 is replaced by a different one with the same seq (head follows).
	for _, q := range []string{
		`ALTER TABLE record_chain DISABLE TRIGGER USER`, `ALTER TABLE record_chain_heads DISABLE TRIGGER USER`,
		`UPDATE record_chain SET entry_hash = '\xdeadbeef' WHERE site_id = $1 AND seq = 3`,
		`UPDATE record_chain_heads SET last_hash = '\xdeadbeef' WHERE site_id = $1`,
		`ALTER TABLE record_chain ENABLE TRIGGER USER`, `ALTER TABLE record_chain_heads ENABLE TRIGGER USER`,
	} {
		var args []any
		if strings.Contains(q, "$1") {
			args = []any{site.site}
		}
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.SignSite(ctx, site.site, "hourly"); !errors.Is(err, signer.ErrConflict) {
		t.Fatalf("conflicting head: err = %v, want ErrConflict", err)
	}
	// The table refuses it too, whatever the signer process does.
	_, err = rolePool(t, "sp_signer").Exec(ctx, `INSERT INTO signed_heads (site_id, seq, entry_hash, signed_at, reason, key_id, signature)
		VALUES ($1, 3, decode(repeat('ab', 32), 'hex'), now(), 'hourly', $2, $3)`, site.site, h.KeyID, h.Signature)
	if err == nil {
		t.Fatal("signed_heads accepted a second hash for a signed seq")
	}
}

// The attack of D-069: the past is edited, then the whole chain is rebuilt so
// chain_first_break is satisfied. Only the signed head still disagrees.
func TestSignedHeadsDetectRewrittenPast(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	s, _ := newSigner(t)
	site, inc := seedChain(t, pool, "sig rewrite")
	if _, err := s.SignSite(ctx, site.site, "hourly"); err != nil {
		t.Fatal(err)
	}
	wantHeadsOK(t, pool, site.site)

	rewriteAndRechain(t, pool, site.site, inc)
	site.scan(t, pool) // life goes on, the chain is longer than the signed head
	wantValid(t, pool, site.site)

	b, err := signer.VerifyHeads(ctx, pool, site.site, nil)
	if err != nil {
		t.Fatal(err)
	}
	if b == nil || b.Seq != 3 {
		t.Fatalf("rewritten past not detected at the signed seq: %+v", b)
	}
	// The chain verify of the app includes the signature check.
	if cb, err := repository.VerifyChain(ctx, pool, site.site, nil, signer.VerifyOptions{}); err != nil || cb == nil || cb.Seq != 3 {
		t.Fatalf("VerifyChain after a re-chained rewrite: %+v %v, want a break at seq 3", cb, err)
	}
	// The signer refuses to anchor the rewritten chain as well.
	if _, err := s.SignSite(ctx, site.site, "hourly"); !errors.Is(err, signer.ErrPastRewritten) {
		t.Fatalf("sign after rewrite: err = %v, want ErrPastRewritten", err)
	}
}

// Edit incident `inc`, drop the site's chain and head, and chain every record again.
func rewriteAndRechain(t *testing.T, pool *pgxpool.Pool, site, inc string) {
	t.Helper()
	ctx := context.Background()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{sql: `ALTER TABLE record_chain DISABLE TRIGGER USER`}, {sql: `ALTER TABLE record_chain_heads DISABLE TRIGGER USER`},
		{`UPDATE incidents SET description = 'nothing happened' WHERE id = $1`, []any{inc}},
		{`DELETE FROM record_chain WHERE site_id = $1`, []any{site}}, {`DELETE FROM record_chain_heads WHERE site_id = $1`, []any{site}},
		{`SELECT chain_append(kind, record_id, 'live') FROM (
		   SELECT * FROM (
		     SELECT 'scan' AS kind, s.id AS record_id, 1 AS o, s.received_at AS ts FROM checkpoint_scans s JOIN routes r ON r.id = s.route_id WHERE r.site_id = $1
		     UNION ALL SELECT 'incident', id, 2, created_at FROM incidents WHERE site_id = $1) u ORDER BY o, ts OFFSET 0) x`, []any{site}},
		{sql: `ALTER TABLE record_chain ENABLE TRIGGER USER`}, {sql: `ALTER TABLE record_chain_heads ENABLE TRIGGER USER`},
	} {
		if _, err := pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("%s: %v", q.sql, err)
		}
	}
}

func TestSignerKeyRotationAndHandover(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	sA, keyA := newSigner(t)
	site, _ := seedChain(t, pool, "sig rotate")
	if _, err := sA.SignSite(ctx, site.site, "hourly"); err != nil {
		t.Fatal(err)
	}
	keyB := newKey(t)
	sigPool := rolePool(t, "sp_signer")

	// The handover needs the current key: a stranger's old key is refused.
	if err := signer.Rotate(ctx, sigPool, newKey(t), keyB, time.Now()); err == nil {
		t.Fatal("rotation accepted an old key that is not the current one")
	}
	if err := signer.Rotate(ctx, sigPool, keyA, keyB, time.Now()); err != nil {
		t.Fatal(err)
	}
	sB, _ := signer.New(sigPool, keyB, stateFile(t))
	if err := sB.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	site.scan(t, pool)
	h, err := sB.SignSite(ctx, site.site, "hourly")
	if err != nil || h.KeyID != pubID(keyB) {
		t.Fatalf("sign with the new key: %v %v", h, err)
	}
	// Only the first key is pinned: the rotation vouches for the second, and the old head still verifies.
	wantHeadsOK(t, pool, site.site, pubID(keyA))
	// A head signed by a key that is not in the keyring never verifies; the old key stays valid for its heads.
	if err := func() *signer.Signer { x, _ := signer.New(sigPool, newKey(t), stateFile(t)); return x }().Bootstrap(ctx); !errors.Is(err, signer.ErrKeyNotInRing) {
		t.Fatalf("unknown key bootstrap: %v, want ErrKeyNotInRing", err)
	}
}

func TestSignerCompromisedKeyStartsNewEpoch(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	sA, keyA := newSigner(t)
	site, _ := seedChain(t, pool, "sig epoch")
	if _, err := sA.SignSite(ctx, site.site, "hourly"); err != nil {
		t.Fatal(err)
	}
	keyC := newKey(t)
	sigPool := rolePool(t, "sp_signer")
	if err := signer.NewEpoch(ctx, sigPool, keyC, "key A leaked", time.Now()); err != nil {
		t.Fatal(err)
	}
	sC, _ := signer.New(sigPool, keyC, stateFile(t))
	if err := sC.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	site.scan(t, pool)
	if _, err := sC.SignSite(ctx, site.site, "hourly"); err != nil {
		t.Fatal(err)
	}
	var epoch int
	if err := pool.QueryRow(ctx, `SELECT epoch FROM keyring WHERE key_id = $1`, pubID(keyC)).Scan(&epoch); err != nil || epoch != 2 {
		t.Fatalf("new key epoch = %d (%v), want 2", epoch, err)
	}
	// A new epoch is not vouched for by the old key: until the client re-pins it, its heads are untrusted.
	b, err := signer.VerifyHeads(ctx, pool, site.site, []string{pubID(keyA)})
	if err != nil || b == nil || b.Seq != 4 {
		t.Fatalf("epoch 2 head without re-pin: %+v %v, want a break at seq 4", b, err)
	}
	wantHeadsOK(t, pool, site.site, pubID(keyA), pubID(keyC))
	// Whoever has the leaked key cannot add a key of epoch 1 afterwards.
	if err := signer.Rotate(ctx, sigPool, keyA, newKey(t), time.Now()); err == nil {
		t.Fatal("the compromised key could still rotate after a new epoch started")
	}
}

func TestRolesAfterHardening(t *testing.T) {
	ctx := context.Background()
	owner := chainPool(t)
	rt := rolePool(t, "sp_runtime")
	sg := rolePool(t, "sp_signer")
	s, _ := seedChain(t, owner, "sig roles")
	_ = s

	mustFail := func(p *pgxpool.Pool, who, sql string) {
		t.Helper()
		if _, err := p.Exec(ctx, sql); err == nil {
			t.Errorf("%s: %q succeeded, want permission denied", who, sql)
		}
	}
	// The runtime role keeps what the app needs: normal writes still chain (chain_append is
	// executable on purpose, D-071) ...
	site := chainSeed(t, owner, "sig roles rt")
	site.scan(t, rt)
	if n := chainLen(t, owner, site.site); n != 1 {
		t.Fatalf("a write through the runtime role chained %d entries, want 1", n)
	}
	wantValid(t, rt, site.site)
	// ... but it cannot reach the chain tables, the hash helper or the triggers directly.
	for _, q := range []string{
		`SELECT chain_entry_hash(gen_random_uuid(), 1, 'scan', gen_random_uuid(), '\x00', '\x00', 1::smallint, 'live', now())`,
		`INSERT INTO record_chain (site_id, seq, kind, record_id, record_hash, prev_hash, entry_hash) VALUES (gen_random_uuid(), 1, 'scan', gen_random_uuid(), '\x00', '\x00', '\x00')`,
		`UPDATE record_chain_heads SET last_seq = last_seq + 1`,
		`DELETE FROM record_chain`,
		`ALTER TABLE record_chain DISABLE TRIGGER USER`,
		`ALTER TABLE incidents DISABLE TRIGGER USER`,
		`INSERT INTO signed_heads (site_id, seq, entry_hash, signed_at, reason, key_id, signature) VALUES (gen_random_uuid(), 1, '\x00', now(), 'hourly', 'x', '\x00')`,
		`INSERT INTO keyring (key_id, epoch, kind, public_key, new_key_sig) VALUES ('x', 1, 'genesis', '\x00', '\x00')`,
	} {
		mustFail(rt, "runtime", q)
	}
	// The signer reads chain tables and writes only its own tables.
	if _, err := sg.Exec(ctx, `SELECT count(*) FROM record_chain`); err != nil {
		t.Errorf("signer cannot read the chain: %v", err)
	}
	for _, q := range []string{
		`SELECT count(*) FROM attendance_records`, `SELECT count(*) FROM incidents`, `UPDATE sites SET name = name`,
		`SELECT chain_append('scan', gen_random_uuid())`,
		`DELETE FROM record_chain`, `UPDATE record_chain_heads SET last_seq = 0`,
		`UPDATE signed_heads SET reason = 'x'`, `DELETE FROM signed_heads`, `DELETE FROM keyring`,
	} {
		mustFail(sg, "signer", q)
	}
	// The app can read signed heads (to verify them) but not write them.
	if _, err := rt.Exec(ctx, `SELECT count(*) FROM signed_heads`); err != nil {
		t.Errorf("runtime cannot read signed_heads: %v", err)
	}
	// Tables added by later migrations are reachable by the runtime role without extra grants.
	if _, err := owner.Exec(ctx, `CREATE TABLE zz_default_priv_probe (id int)`); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Exec(ctx, `INSERT INTO zz_default_priv_probe VALUES (1)`); err != nil {
		t.Errorf("default privileges missing for the runtime role: %v", err)
	}
	_, _ = owner.Exec(ctx, `DROP TABLE zz_default_priv_probe`)
}

// ── Review fixes (PR #66): the owner role must not be able to make the signer forget ──

func stateFile(t *testing.T) string { return filepath.Join(t.TempDir(), "signed-heads.jsonl") }

func newStateSigner(t *testing.T) (*signer.Signer, ed25519.PrivateKey, string) {
	t.Helper()
	resetKeyring(t)
	key := newKey(t)
	state := stateFile(t)
	s, err := signer.New(rolePool(t, "sp_signer"), key, state)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Bootstrap(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s, key, state
}

func wipeSignedHeads(t *testing.T, pool *pgxpool.Pool, site string) {
	t.Helper()
	ctx := context.Background()
	for _, q := range []string{`ALTER TABLE signed_heads DISABLE TRIGGER USER`, `DELETE FROM signed_heads WHERE site_id = '` + site + `'`, `ALTER TABLE signed_heads ENABLE TRIGGER USER`} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
}

// The owner wipes signed_heads (its memory in the database), rewrites the past and
// re-chains it. The signer must still refuse, from its own record on its volume.
func TestSignerRemembersWhenTheOwnerWipesSignedHeads(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	s, _, state := newStateSigner(t)
	site, inc := seedChain(t, pool, "sig wipe rewrite")
	if _, err := s.SignSite(ctx, site.site, "hourly"); err != nil {
		t.Fatal(err)
	}
	wipeSignedHeads(t, pool, site.site)
	rewriteAndRechain(t, pool, site.site, inc)
	site.scan(t, pool)
	wantValid(t, pool, site.site) // the chain itself looks intact

	// 1. It refuses to sign and says why: heads it has on disk are missing from the database.
	if _, err := s.SignSite(ctx, site.site, "hourly"); !errors.Is(err, signer.ErrHeadsLost) {
		t.Fatalf("after the wipe: err = %v, want ErrHeadsLost", err)
	}
	if n := countHeads(t, pool, site.site); n != 0 {
		t.Fatalf("the signer stored %d heads while refusing", n)
	}
	// 2. Verify, given the signer's own record, reports the rewritten past.
	local, err := signer.LoadHighWater(state)
	if err != nil {
		t.Fatal(err)
	}
	b, err := signer.Verify(ctx, pool, site.site, nil, signer.VerifyOptions{Local: local.Heads()})
	if err != nil || b == nil || b.Seq != 3 {
		t.Fatalf("verify with the signer's record: %+v %v, want a break at seq 3", b, err)
	}
	// 3. Even once the lost heads are restored, the rewritten past is not anchored.
	if n, err := s.RestoreHeads(ctx); err != nil || n != 1 {
		t.Fatalf("restore: %d %v, want 1", n, err)
	}
	if _, err := s.SignSite(ctx, site.site, "hourly"); !errors.Is(err, signer.ErrPastRewritten) {
		t.Fatalf("after restore: err = %v, want ErrPastRewritten", err)
	}
}

// No database memory at all and a shorter chain: the on-disk record still refuses a lower seq.
func TestSignerRefusesLowerSeqFromItsOwnRecord(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	s, _, _ := newStateSigner(t)
	site, _ := seedChain(t, pool, "sig wipe lower")
	if _, err := s.SignSite(ctx, site.site, "hourly"); err != nil {
		t.Fatal(err)
	}
	wipeSignedHeads(t, pool, site.site)
	dropNewestEntry(t, pool, site.site)
	if _, err := s.RestoreHeads(ctx); err != nil {
		t.Fatal(err)
	}
	wipeSignedHeads(t, pool, site.site) // and wiped again right before the next tick
	if _, err := s.SignSite(ctx, site.site, "hourly"); !errors.Is(err, signer.ErrHeadsLost) {
		t.Fatalf("err = %v, want ErrHeadsLost", err)
	}
	if _, err := s.RestoreHeads(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SignSite(ctx, site.site, "hourly"); !errors.Is(err, signer.ErrLowerSeq) {
		t.Fatalf("err = %v, want ErrLowerSeq", err)
	}
}

func countHeads(t *testing.T, pool *pgxpool.Pool, site string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM signed_heads WHERE site_id = $1`, site).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A crash between the disk write and the database insert is repaired, not blocked.
func TestSignerRepairsAHeadWrittenToDiskButNotStored(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	s, _, _ := newStateSigner(t)
	site, _ := seedChain(t, pool, "sig crash gap")
	h, err := s.SignSite(ctx, site.site, "hourly")
	if err != nil {
		t.Fatal(err)
	}
	wipeSignedHeads(t, pool, site.site) // as if the insert never happened; the chain is untouched
	site.scan(t, pool)
	h2, err := s.SignSite(ctx, site.site, "hourly")
	if err != nil || h2.Seq != 4 {
		t.Fatalf("sign after a crash gap: %v %v", h2, err)
	}
	if n := countHeads(t, pool, site.site); n != 2 {
		t.Fatalf("heads after repair = %d (first was seq %d), want 2", n, h.Seq)
	}
	wantHeadsOK(t, pool, site.site)
}

func TestSignerExportsHeadsForOfflineAnchoring(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	s, key, _ := newStateSigner(t)
	site, _ := seedChain(t, pool, "sig export")
	h, err := s.SignSite(ctx, site.site, "day_end")
	if err != nil {
		t.Fatal(err)
	}
	wipeSignedHeads(t, pool, site.site) // the export does not depend on the database
	var buf bytes.Buffer
	if err := s.Export(ctx, &buf, ""); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Heads []struct {
			SiteID    string `json:"site_id"`
			EntryHash string `json:"entry_hash"`
			SignedAt  string `json:"signed_at"`
			KeyID     string `json:"key_id"`
			Signature string `json:"signature"`
			Seq       int64  `json:"seq"`
		} `json:"heads"`
		Keyring []struct {
			KeyID     string `json:"key_id"`
			PublicKey string `json:"public_key"`
		} `json:"keyring"`
	}
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
		t.Fatalf("export is not JSON: %v\n%s", err, buf.String())
	}
	if len(out.Heads) != 1 || out.Heads[0].Seq != h.Seq || out.Heads[0].KeyID != pubID(key) || len(out.Keyring) != 1 {
		t.Fatalf("export = %+v", out)
	}
	hash, _ := hex.DecodeString(out.Heads[0].EntryHash)
	sig, _ := hex.DecodeString(out.Heads[0].Signature)
	at, _ := time.Parse(time.RFC3339Nano, out.Heads[0].SignedAt)
	if !ed25519.Verify(key.Public().(ed25519.PublicKey), signer.HeadPayload(out.Heads[0].SiteID, h.Seq, hash, at, pubID(key)), sig) {
		t.Fatal("an exported head does not verify with the public key")
	}
}

// A second handover from the same key is a fork: neither successor is trusted.
func TestVerifyRejectsAForkedHandover(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	sA, keyA, _ := newStateSigner(t)
	site, _ := seedChain(t, pool, "sig fork")
	if _, err := sA.SignSite(ctx, site.site, "hourly"); err != nil {
		t.Fatal(err)
	}
	keyB, keyC := newKey(t), newKey(t)
	sigPool := rolePool(t, "sp_signer")
	if err := signer.Rotate(ctx, sigPool, keyA, keyB, time.Now()); err != nil {
		t.Fatal(err)
	}
	sB, err := signer.New(sigPool, keyB, stateFile(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := sB.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	site.scan(t, pool)
	if _, err := sB.SignSite(ctx, site.site, "hourly"); err != nil {
		t.Fatal(err)
	}
	wantHeadsOK(t, pool, site.site, pubID(keyA))
	// The old key (leaked) vouches for a second successor; the owner inserts it into the keyring.
	insertForkedRotation(t, pool, keyA, keyC)
	b, err := signer.VerifyHeads(ctx, pool, site.site, []string{pubID(keyA)})
	if err != nil || b == nil || !strings.Contains(b.Reason, "fork") {
		t.Fatalf("forked handover: %+v %v, want a break mentioning the fork", b, err)
	}
	// A key reachable from nothing pinned is refused even when it has a valid self-signature.
	b, err = signer.VerifyHeads(ctx, pool, site.site, []string{pubID(newKey(t))})
	if err != nil || b == nil {
		t.Fatalf("unpinned root: %+v %v, want a break", b, err)
	}
}

func insertForkedRotation(t *testing.T, pool *pgxpool.Pool, oldKey, newKey ed25519.PrivateKey) {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Microsecond)
	pub := newKey.Public().(ed25519.PublicKey)
	id, prev := signer.KeyID(pub), pubID(oldKey)
	payload := signer.KeyPayload(signer.KindRotation, 1, id, pub, prev, now)
	if _, err := pool.Exec(context.Background(), `INSERT INTO keyring (key_id, epoch, kind, public_key, prev_key_id, created_at, new_key_sig, prev_key_sig)
		VALUES ($1, 1, 'rotation', $2, $3, $4, $5, $6)`, id, []byte(pub), prev, now, ed25519.Sign(newKey, payload), ed25519.Sign(oldKey, payload)); err != nil {
		t.Fatal(err)
	}
}

func TestSignerCanonicalisesTheSiteID(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	s, _, _ := newStateSigner(t)
	site, _ := seedChain(t, pool, "sig upper")
	upper := strings.ToUpper(site.site)
	h, err := s.SignSite(ctx, upper, "on_demand")
	if err != nil {
		t.Fatal(err)
	}
	if h.SiteID != site.site {
		t.Fatalf("stored site id %q, want the lowercase %q", h.SiteID, site.site)
	}
	for _, id := range []string{upper, site.site} {
		wantHeadsOK(t, pool, id)
	}
	for _, bad := range []string{"", "not-a-uuid", site.site + "x", "{" + site.site + "}", strings.ReplaceAll(site.site, "-", "")} {
		if _, err := s.SignSite(ctx, bad, "on_demand"); err == nil {
			t.Errorf("SignSite accepted site id %q", bad)
		}
	}
	// The table refuses shapes that cannot be a real signature or key id.
	for _, q := range []string{
		`INSERT INTO signed_heads (site_id, seq, entry_hash, signed_at, reason, key_id, signature) SELECT gen_random_uuid(), 1, '\x00', now(), 'hourly', key_id, signature FROM signed_heads LIMIT 1`,
		`INSERT INTO signed_heads (site_id, seq, entry_hash, signed_at, reason, key_id, signature) SELECT gen_random_uuid(), 1, entry_hash, now(), 'hourly', key_id, '\x00' FROM signed_heads LIMIT 1`,
	} {
		if _, err := rolePool(t, "sp_signer").Exec(ctx, q); err == nil {
			t.Errorf("signed_heads accepted a malformed row: %s", q)
		}
	}
}

func TestVerifyReportsUnsignedAndStale(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	s, _, _ := newStateSigner(t)
	site, _ := seedChain(t, pool, "sig unsigned")

	// A chain with entries and no signed head is not "fine".
	b, err := signer.VerifyHeads(ctx, pool, site.site, nil)
	if err != nil || b == nil || b.Status != signer.StatusUnsigned {
		t.Fatalf("unsigned chain: %+v %v, want status UNSIGNED", b, err)
	}
	// An empty chain has nothing to sign.
	empty := chainSeed(t, pool, "sig empty")
	if b, err := signer.VerifyHeads(ctx, pool, empty.site, nil); err != nil || b != nil {
		t.Fatalf("empty chain: %+v %v, want ok", b, err)
	}

	if _, err := s.SignSite(ctx, site.site, "hourly"); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(3 * time.Hour)
	opts := signer.VerifyOptions{MaxAge: 2 * time.Hour, Now: later}
	// Quiet site: the newest head still covers the whole chain, however old it is.
	if b, err := signer.Verify(ctx, pool, site.site, nil, opts); err != nil || b != nil {
		t.Fatalf("quiet site: %+v %v, want ok", b, err)
	}
	// Entries after the newest head, and that head older than the limit: stale.
	site.scan(t, pool)
	b, err = signer.Verify(ctx, pool, site.site, nil, opts)
	if err != nil || b == nil || b.Status != signer.StatusStale {
		t.Fatalf("stale: %+v %v, want status STALE", b, err)
	}
	if b, err := signer.Verify(ctx, pool, site.site, nil, signer.VerifyOptions{MaxAge: 2 * time.Hour}); err != nil || b != nil {
		t.Fatalf("fresh head within the limit: %+v %v, want ok", b, err)
	}
}

// The signer crashed after the disk write and before the commit, and the site has had no
// new entry since: the repair must be committed, not rolled back with the early return.
func TestSignerRepairsAQuietSiteAfterACrash(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	s, _, state := newStateSigner(t)
	site, _ := seedChain(t, pool, "sig crash quiet")
	h, err := s.SignSite(ctx, site.site, "hourly")
	if err != nil {
		t.Fatal(err)
	}
	wipeSignedHeads(t, pool, site.site) // the insert never committed; the chain has not moved

	// On-demand signing returns the head and the repair sticks.
	h2, err := s.SignSite(ctx, site.site, "on_demand")
	if err != nil || h2.Seq != h.Seq {
		t.Fatalf("on-demand sign on a quiet site after a crash: %v %v", h2, err)
	}
	if n := countHeads(t, pool, site.site); n != 1 {
		t.Fatalf("heads in the database after the repair = %d, want 1 (the repair was rolled back)", n)
	}
	local, _ := signer.LoadHighWater(state)
	if b, err := signer.Verify(ctx, pool, site.site, nil, signer.VerifyOptions{Local: local.Heads()}); err != nil || b != nil {
		t.Fatalf("verify after the repair: %+v %v", b, err)
	}

	// Same through the periodic tick, for a second site.
	site2, _ := seedChain(t, pool, "sig crash quiet 2")
	if _, err := s.SignSite(ctx, site2.site, "hourly"); err != nil {
		t.Fatal(err)
	}
	wipeSignedHeads(t, pool, site2.site)
	_, _ = s.SignDue(ctx) // other tests leave broken chains in the shared database; only this site matters
	if n := countHeads(t, pool, site2.site); n != 1 {
		t.Fatalf("heads after a tick = %d, want 1", n)
	}
}

// The append-only tables (flag_reviews, export_audit) are guarded by a trigger, and
// since the owner/runtime split also by privileges: the runtime role can add and read
// rows but holds no UPDATE, DELETE or TRUNCATE on them (TAQ-57). The trigger stays as
// the second lock for the owner role.
func TestRuntimeRoleCannotChangeAppendOnlyTables(t *testing.T) {
	ctx := context.Background()
	owner := chainPool(t)
	rt := rolePool(t, "sp_runtime")
	site, _ := seedChain(t, owner, "sig append only")

	// What the app does keeps working: insert (first review wins) and read.
	if _, err := rt.Exec(ctx, `INSERT INTO flag_reviews (kind, record_id, flag, site_id, reviewed_by) VALUES ('scan', gen_random_uuid(), 'x', $1, 'sup')
		ON CONFLICT (kind, record_id, flag) DO NOTHING`, site.site); err != nil {
		t.Fatalf("runtime cannot insert flag_reviews: %v", err)
	}
	if _, err := rt.Exec(ctx, `INSERT INTO export_audit (realm, site_id, actor, kind, range_from, range_to, result)
		VALUES ('r', $1, 'sup', 'bundle', now(), now(), 'ok')`, site.site); err != nil {
		t.Fatalf("runtime cannot insert export_audit: %v", err)
	}
	for _, tbl := range []string{"flag_reviews", "export_audit"} {
		if _, err := rt.Exec(ctx, `SELECT count(*) FROM `+tbl); err != nil {
			t.Errorf("runtime cannot read %s: %v", tbl, err)
		}
		for _, q := range []string{`UPDATE ` + tbl + ` SET id = id`, `DELETE FROM ` + tbl, `TRUNCATE ` + tbl} {
			_, err := rt.Exec(ctx, q)
			if err == nil || !strings.Contains(err.Error(), "permission denied") {
				t.Errorf("runtime %q: err = %v, want permission denied from the privilege (not only the trigger)", q, err)
			}
		}
		// The owner is bound by the trigger alone (flag_reviews: updates only; its rows go with their site).
		if _, err := owner.Exec(ctx, `UPDATE `+tbl+` SET id = id`); err == nil {
			t.Errorf("owner updated %s: the trigger is gone", tbl)
		}
	}
	// chain_append keeps working for the runtime role (the chain tables are not touched directly).
	chainSeed(t, owner, "sig append only chain").scan(t, rt)
}

// ── TAQ-57: the signer's own record under restarts, restores and tampering ──

// restart is a new signer process: same key, same volume, nothing in memory.
func restart(t *testing.T, key ed25519.PrivateKey, state string) (*signer.Signer, []string) {
	t.Helper()
	s, err := signer.New(rolePool(t, "sp_signer"), key, state)
	if err != nil {
		t.Fatal(err)
	}
	rejected, err := s.Startup(context.Background())
	if err != nil {
		t.Fatalf("startup: %v", err)
	}
	return s, rejected
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The volume comes back from an older snapshot: the file lacks the newest heads, the
// database has them. That is not a loss (nothing the file holds is missing from the
// database), so signing goes on, and nothing is refused or re-signed below a stored head.
func TestSignerKeepsGoingOnAVolumeRestoredFromAnOlderSnapshot(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	s, key, state := newStateSigner(t)
	site, _ := seedChain(t, pool, "sig old snapshot")
	if _, err := s.SignSite(ctx, site.site, "hourly"); err != nil {
		t.Fatal(err)
	}
	snapshot := readFile(t, state)
	site.scan(t, pool)
	if h, err := s.SignSite(ctx, site.site, "hourly"); err != nil || h.Seq != 4 {
		t.Fatalf("second head: %v %v", h, err)
	}
	if err := os.WriteFile(state, snapshot, 0o600); err != nil { // the older snapshot comes back
		t.Fatal(err)
	}

	s2, rejected := restart(t, key, state)
	if len(rejected) != 0 {
		t.Fatalf("a valid older file had lines set aside: %v", rejected)
	}
	// Same head again: idempotent, no new row. Then a new entry signs normally.
	if h, err := s2.SignSite(ctx, site.site, "on_demand"); err != nil || h.Seq != 4 {
		t.Fatalf("after the restore: %v %v, want the stored head at seq 4", h, err)
	}
	site.scan(t, pool)
	if h, err := s2.SignSite(ctx, site.site, "hourly"); err != nil || h.Seq != 5 {
		t.Fatalf("new head after the restore: %v %v", h, err)
	}
	if n := countHeads(t, pool, site.site); n != 3 {
		t.Fatalf("heads in the database = %d, want 3", n)
	}
	local, err := signer.LoadHighWater(state)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := signer.Verify(ctx, pool, site.site, nil, signer.VerifyOptions{Local: local.Heads()}); err != nil || b != nil {
		t.Fatalf("verify: %+v %v", b, err)
	}
}

// Two sites, one of them lost from the database: that site is refused, loudly, and the
// other one keeps being signed.
func TestSignerRefusesOnlyTheSiteThatLostItsHeads(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	s, _, _ := newStateSigner(t)
	a, _ := seedChain(t, pool, "sig two sites a")
	b, _ := seedChain(t, pool, "sig two sites b")
	for _, st := range []chainSite{a, b} {
		if _, err := s.SignSite(ctx, st.site, "hourly"); err != nil {
			t.Fatal(err)
		}
	}
	// Site b has signed twice, so more than the newest head is gone (one newest head is the
	// repairable crash gap); a lost newest-only head is covered by the crash-repair tests.
	b.scan(t, pool)
	if _, err := s.SignSite(ctx, b.site, "hourly"); err != nil {
		t.Fatal(err)
	}
	wipeSignedHeads(t, pool, b.site)
	a.scan(t, pool)
	b.scan(t, pool)

	if _, err := s.SignSite(ctx, b.site, "on_demand"); !errors.Is(err, signer.ErrHeadsLost) {
		t.Fatalf("site b: err = %v, want ErrHeadsLost", err)
	}
	h, err := s.SignSite(ctx, a.site, "on_demand")
	if err != nil || h.Seq != 4 {
		t.Fatalf("site a was blocked by site b: %v %v", h, err)
	}
	if n := countHeads(t, pool, b.site); n != 0 {
		t.Fatalf("site b has %d heads stored while refused", n)
	}
}

// A torn last line is cut off by the signer's own startup, and by nothing else: the
// read-only paths (verify, export, restore-heads) leave the file as it is. A forged high
// head appended by a writer of the volume is set aside, not obeyed.
func TestSignerStartupRepairsATornLineAndIgnoresAForgedHead(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	s, key, state := newStateSigner(t)
	site, _ := seedChain(t, pool, "sig torn forged")
	if _, err := s.SignSite(ctx, site.site, "hourly"); err != nil {
		t.Fatal(err)
	}
	good := readFile(t, state)

	// The writer appends a fake head with a huge seq (and a bogus signature), then a crash tears the last line.
	forged := `{"site_id":"` + site.site + `","seq":999999,"entry_hash":"` + strings.Repeat("ab", 32) + `","signed_at":"2026-12-01T00:00:00Z","reason":"hourly","key_id":"` +
		pubID(key) + `","signature":"` + strings.Repeat("00", 64) + `"}` + "\n"
	torn := `{"site_id":"` + site.site + `","seq":4,"entry_ha`
	if err := os.WriteFile(state, append(append(append([]byte{}, good...), forged...), torn...), 0o600); err != nil {
		t.Fatal(err)
	}
	damaged := readFile(t, state)

	// verify, export and restore-heads: read-only. The forged line does not count; the file is untouched.
	ro, err := signer.New(rolePool(t, "sp_signer"), key, state)
	if err != nil {
		t.Fatal(err)
	}
	rejected, err := ro.Authenticate(ctx)
	if err != nil || len(rejected) != 1 {
		t.Fatalf("authenticate: rejected %v, err %v, want the forged line set aside", rejected, err)
	}
	var out bytes.Buffer
	if err := ro.Export(ctx, &out, site.site); err != nil || strings.Contains(out.String(), "999999") {
		t.Fatalf("export carried the forged head (%v): %s", err, out.String())
	}
	if n, err := ro.RestoreHeads(ctx); err != nil || n != 0 {
		t.Fatalf("restore-heads inserted %d (%v), want 0", n, err)
	}
	if hw, err := signer.ReadState(ctx, rolePool(t, "sp_signer"), state); err != nil || len(hw.Rejected()) != 1 {
		t.Fatalf("verify's read of the file: %v %v, want the forged line set aside", hw, err)
	}
	if !bytes.Equal(readFile(t, state), damaged) {
		t.Fatal("a read-only command changed the high-water file")
	}

	// The signer's own startup repairs the tail and signs on: the fake seq 999999 does not block it.
	s2, rejected := restart(t, key, state)
	if len(rejected) != 1 {
		t.Fatalf("startup rejected %v, want the forged line", rejected)
	}
	if bytes.HasSuffix(readFile(t, state), []byte("entry_ha")) {
		t.Fatal("the torn line was not cut by the signer's startup")
	}
	site.scan(t, pool)
	h, err := s2.SignSite(ctx, site.site, "hourly")
	if err != nil || h.Seq != 4 {
		t.Fatalf("signing after the forged head: %v %v", h, err)
	}
	if _, rej := restart(t, key, state); len(rej) != 1 {
		t.Fatalf("after another restart rejected = %v, want the same single forged line", rej)
	}
}

// Same crash as TestSignerRepairsAQuietSiteAfterACrash, but the signer process restarted in between.
func TestSignerRepairsAQuietSiteAfterARestart(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	s, key, state := newStateSigner(t)
	site, _ := seedChain(t, pool, "sig crash restart")
	h, err := s.SignSite(ctx, site.site, "hourly")
	if err != nil {
		t.Fatal(err)
	}
	wipeSignedHeads(t, pool, site.site) // the insert never committed; the chain has not moved

	s2, _ := restart(t, key, state)
	h2, err := s2.SignSite(ctx, site.site, "on_demand")
	if err != nil || h2.Seq != h.Seq {
		t.Fatalf("on-demand sign after a restart: %v %v", h2, err)
	}
	if n := countHeads(t, pool, site.site); n != 1 {
		t.Fatalf("heads in the database after the repair = %d, want 1", n)
	}
	wantHeadsOK(t, pool, site.site)
}

// A damaged high-water file (hard error) stops the signer; the runbook's recovery works:
// move the file aside, put the latest offline backup (or nothing) in its place, start, and
// restore-heads re-inserts what the database lacks.
func TestSignerHardErrorThenRecovery(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	s, key, state := newStateSigner(t)
	site, _ := seedChain(t, pool, "sig hard error")
	if _, err := s.SignSite(ctx, site.site, "hourly"); err != nil {
		t.Fatal(err)
	}
	backup := readFile(t, state) // the offline copy taken after the first head
	site.scan(t, pool)
	if _, err := s.SignSite(ctx, site.site, "hourly"); err != nil {
		t.Fatal(err)
	}

	// A line is removed from the file: the signer will not start, and restore-heads (same file) refuses too.
	lines := bytes.SplitAfter(readFile(t, state), []byte("\n"))
	if err := os.WriteFile(state, bytes.Join(lines[1:], nil), 0o600); err != nil { // line 1 gone
		t.Fatal(err)
	}
	broken, err := signer.New(rolePool(t, "sp_signer"), key, state)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := broken.Startup(ctx); err == nil {
		t.Fatal("the signer started on a file with a removed line")
	}
	if _, err := broken.RestoreHeads(ctx); err == nil {
		t.Fatal("restore-heads read a damaged file")
	}

	// Recovery 1: the file is moved aside and the offline backup put in its place.
	if err := os.Rename(state, state+".damaged"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(state, backup, 0o600); err != nil {
		t.Fatal(err)
	}
	wipeSignedHeads(t, pool, site.site) // the database also lost its rows
	s2, rejected := restart(t, key, state)
	if len(rejected) != 0 {
		t.Fatalf("rejected %v", rejected)
	}
	if n, err := s2.RestoreHeads(ctx); err != nil || n != 1 {
		t.Fatalf("restore-heads from the backup: %d %v, want 1", n, err)
	}
	if h, err := s2.SignSite(ctx, site.site, "hourly"); err != nil || h.Seq != 4 {
		t.Fatalf("sign after the recovery: %v %v", h, err)
	}
	wantHeadsOK(t, pool, site.site)

	// Recovery 2: no backup at all. The database still remembers, so the signer starts empty and keeps refusing lower or different heads.
	if err := os.Rename(state, state+".second"); err != nil {
		t.Fatal(err)
	}
	s3, _ := restart(t, key, state)
	dropNewestEntry(t, pool, site.site)
	if _, err := s3.SignSite(ctx, site.site, "on_demand"); !errors.Is(err, signer.ErrLowerSeq) {
		t.Fatalf("without a file the database must still refuse a lower head: %v", err)
	}
}

// Lines added to the file while the signer runs are seen on the next tick, not only at the next start.
func TestSignerSeesAForgedLineAddedWhileRunning(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	s, key, state := newStateSigner(t)
	site, _ := seedChain(t, pool, "sig live forged")
	if _, err := s.SignSite(ctx, site.site, "hourly"); err != nil {
		t.Fatal(err)
	}
	rep, err := s.CheckState(ctx)
	if err != nil || len(rep.Rejected) != 0 {
		t.Fatalf("clean file: %+v %v", rep, err)
	}
	health := signer.NewHealth(rep)
	forge := func(seq int) {
		line := `{"site_id":"` + site.site + `","seq":` + strconv.Itoa(seq) + `,"entry_hash":"` + strings.Repeat("ab", 32) + `","signed_at":"2026-12-01T00:00:00Z","reason":"hourly","key_id":"` +
			pubID(key) + `","signature":"` + strings.Repeat("00", 64) + `"}` + "\n"
		f, err := os.OpenFile(state, os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.WriteString(line)
		_ = f.Close()
	}
	for want := 1; want <= 2; want++ {
		forge(900000 + want)
		rep, err = s.CheckState(ctx)
		if err != nil || len(rep.Rejected) != want {
			t.Fatalf("after %d forged line(s): %+v %v", want, rep, err)
		}
		if fresh := health.Observe(rep, err); len(fresh) != 1 {
			t.Fatalf("fresh lines = %d, want 1", len(fresh))
		}
		if len(health.Problems()) != 1 {
			t.Fatalf("health after a forged line while running: %v", health.Problems())
		}
	}
	// The signer itself is not wedged by them.
	site.scan(t, pool)
	if h, err := s.SignSite(ctx, site.site, "hourly"); err != nil || h.Seq != 4 {
		t.Fatalf("sign: %v %v", h, err)
	}
}

// The owner wipes signed_heads AND the keyring; the signer starts with a new key. Lines signed by the
// old key are set aside (not heads this keyring knows) and that must be loud, since ErrHeadsLost cannot fire.
func TestSignerFlagsAWipedKeyring(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	s, _, state := newStateSigner(t)
	site, _ := seedChain(t, pool, "sig wiped keyring")
	if _, err := s.SignSite(ctx, site.site, "hourly"); err != nil {
		t.Fatal(err)
	}
	resetKeyring(t) // signed_heads and keyring both gone
	s2, _ := restart(t, newKey(t), state)
	rep, err := s2.CheckState(ctx)
	if err != nil || len(rep.Rejected) != 1 || rep.UnknownKeyAtKnownSite != 1 {
		t.Fatalf("report after a wiped keyring: %+v %v", rep, err)
	}
	if p := signer.NewHealth(rep).Problems(); len(p) != 1 || !strings.Contains(p[0], "keyring") {
		t.Fatalf("health: %v", p)
	}
}

// countingDB counts the queries the signer sends.
type countingDB struct {
	signer.DB
	queries int
}

func (c *countingDB) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	c.queries++
	return c.DB.Query(ctx, sql, args...)
}

func (c *countingDB) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	c.queries++
	return c.DB.QueryRow(ctx, sql, args...)
}

// A writer of the volume adds many lines for the same site: the check costs the same few queries per tick.
func TestCheckStateQueryCountDoesNotGrowWithForgedLines(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	s, key, state := newStateSigner(t)
	site, _ := seedChain(t, pool, "sig many forged")
	if _, err := s.SignSite(ctx, site.site, "hourly"); err != nil {
		t.Fatal(err)
	}
	cdb := &countingDB{DB: rolePool(t, "sp_signer")}
	cs, err := signer.New(cdb, key, state)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cs.Startup(ctx); err != nil {
		t.Fatal(err)
	}
	other := newKey(t) // a key the keyring lacks
	f, _ := os.OpenFile(state, os.O_WRONLY|os.O_APPEND, 0o600)
	for i := 0; i < 50; i++ {
		line := `{"site_id":"` + site.site + `","seq":` + strconv.Itoa(1000+i) + `,"entry_hash":"` + strings.Repeat("ab", 32) + `","signed_at":"2026-12-01T00:00:00Z","reason":"hourly","key_id":"` +
			pubID(other) + `","signature":"` + strings.Repeat("00", 64) + `"}` + "\n"
		_, _ = f.WriteString(line)
	}
	_ = f.Close()
	cdb.queries = 0
	rep, err := cs.CheckState(ctx)
	if err != nil || len(rep.Rejected) != 50 || rep.UnknownKeyAtKnownSite != 50 {
		t.Fatalf("report: %d rejected, %d at a known site, %v", len(rep.Rejected), rep.UnknownKeyAtKnownSite, err)
	}
	if cdb.queries > 3 {
		t.Fatalf("CheckState sent %d queries for 50 forged lines, want a constant few", cdb.queries)
	}
}

type failingQueryDB struct{ signer.DB }

// Query fails only for the site lookup, so the error cannot come from anywhere else.
func (f failingQueryDB) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if strings.Contains(sql, "record_chain_heads") {
		return nil, errors.New("database down")
	}
	return f.DB.Query(ctx, sql, args...)
}

// A database error while looking up the sites of set-aside lines is an error (and so a red health),
// not "no known site".
func TestCheckStateFailsLoudOnADatabaseError(t *testing.T) {
	ctx := context.Background()
	pool := chainPool(t)
	s, key, state := newStateSigner(t)
	site, _ := seedChain(t, pool, "sig lookup error")
	if _, err := s.SignSite(ctx, site.site, "hourly"); err != nil {
		t.Fatal(err)
	}
	f, _ := os.OpenFile(state, os.O_WRONLY|os.O_APPEND, 0o600)
	_, _ = f.WriteString(`{"site_id":"` + site.site + `","seq":999,"entry_hash":"` + strings.Repeat("ab", 32) + `","signed_at":"2026-12-01T00:00:00Z","reason":"hourly","key_id":"` +
		pubID(newKey(t)) + `","signature":"` + strings.Repeat("00", 64) + `"}` + "\n")
	_ = f.Close()
	bad, err := signer.New(failingQueryDB{rolePool(t, "sp_signer")}, key, state)
	if err != nil {
		t.Fatal(err)
	}
	_, cerr := bad.CheckState(ctx)
	if cerr == nil || !strings.Contains(cerr.Error(), "database down") {
		t.Fatalf("CheckState = %v, want the lookup error", cerr)
	}
	h := signer.NewHealth(signer.StateReport{})
	h.Observe(signer.StateReport{}, cerr)
	if len(h.Problems()) == 0 {
		t.Fatal("health stayed green on a database error")
	}
}
