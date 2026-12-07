//go:build integration

package integration

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"net/http"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/securepatrol/backend/internal/chainproof"
	"github.com/securepatrol/backend/internal/handler"
	"github.com/securepatrol/backend/internal/signer"
)

// Per-record chain check (TAQ-60, D-086): GET .../chain of one attendance
// record, scan or incident.

type recordSite struct {
	chainSite
	e                          *env
	s                          *signer.Signer
	key                        ed25519.PrivateKey
	att, scanID, inc, am, user string
}

// seedRecords makes a realm1 site holding one record of each kind and a fresh
// signer keyring that has not signed anything yet.
func seedRecords(t *testing.T, name string) *recordSite {
	t.Helper()
	ctx := context.Background()
	r := &recordSite{e: newEnv(t)}
	r.s, r.key = newSigner(t)
	r.chainSite = chainSeed(t, r.e.pool, name+" "+uuid.NewString())
	ownerExec(t, r.e.pool, `UPDATE sites SET keycloak_realm = '`+realm1+`' WHERE id = '`+r.site+`'`)
	r.att = r.attendance(t, r.e.pool)
	r.scanID = r.scan(t, r.e.pool)
	r.inc = r.incident(t, r.e.pool)
	if err := r.e.pool.QueryRow(ctx, `INSERT INTO incident_amendments (incident_id, changes, reason, amended_by)
		VALUES ($1, '{"severity": "high"}', 'checked', 'admin') RETURNING id`, r.inc).Scan(&r.am); err != nil {
		t.Fatal(err)
	}
	ownerExec(t, r.e.pool, `SELECT chain_append('incident_amendment', '`+r.am+`')`)
	r.user = r.e.web(realm1, "rec-"+uuid.NewString(), "admin")
	return r
}

func (r *recordSite) path(kind string) string {
	switch kind {
	case "attendance":
		return "/api/v1/attendance/" + r.att + "/chain"
	case "scan":
		return "/api/v1/patrol/scans/" + r.scanID + "/chain"
	}
	return "/api/v1/incidents/" + r.inc + "/chain"
}

func (r *recordSite) check(t *testing.T, kind string) map[string]any {
	t.Helper()
	return r.e.expect(r.e.do("GET", r.path(kind), r.user, "", nil), http.StatusOK, kind+" chain").obj()
}

// want asserts the overall state and the record's own state and reason.
func (r *recordSite) want(t *testing.T, kind, state, reason string) map[string]any {
	t.Helper()
	body := r.check(t, kind)
	rec, _ := body["record"].(map[string]any)
	got, _ := rec["reason"].(string)
	if body["state"] != state || rec["state"] != state || got != reason {
		t.Fatalf("%s: state %v / %v reason %q, want %s %q", kind, body["state"], rec["state"], got, state, reason)
	}
	return rec
}

func (r *recordSite) sign(t *testing.T) {
	t.Helper()
	if _, err := r.s.SignSite(context.Background(), r.site, "on_demand"); err != nil {
		t.Fatal(err)
	}
}

// tamper runs SQL as the database owner with the guards off, as an attacker would.
func (r *recordSite) tamper(t *testing.T, sql string, args ...any) {
	t.Helper()
	ctx := context.Background()
	tables := []string{"record_chain", "record_chain_heads", "signed_heads", "keyring"}
	for _, tb := range tables {
		ownerExec(t, r.e.pool, `ALTER TABLE `+tb+` DISABLE TRIGGER USER`)
	}
	defer func() {
		for _, tb := range tables {
			ownerExec(t, r.e.pool, `ALTER TABLE `+tb+` ENABLE TRIGGER USER`)
		}
	}()
	if _, err := r.e.pool.Exec(ctx, sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

var recordKinds = []string{"attendance", "scan", "incident"}

func TestRecordChainUnsignedThenSigned(t *testing.T) {
	r := seedRecords(t, "rec states")
	ids := map[string]string{"attendance": r.att, "scan": r.scanID, "incident": r.inc}
	for _, k := range recordKinds {
		rec := r.want(t, k, "unsigned", "")
		var seq int64
		var hash []byte
		if err := r.e.pool.QueryRow(context.Background(), `SELECT seq, entry_hash FROM record_chain WHERE record_id = $1 ORDER BY seq DESC LIMIT 1`, ids[k]).Scan(&seq, &hash); err != nil {
			t.Fatal(err)
		}
		if rec["seq"] != float64(seq) || rec["entry_hash"] != hex.EncodeToString(hash) || rec["chained_at"] == "" || rec["kind"] != k || rec["record_id"] != ids[k] {
			t.Fatalf("%s: entry in the answer = %v, want seq %d hash %x", k, rec, seq, hash)
		}
		if _, ok := rec["signed_at"]; ok {
			t.Fatalf("%s: unsigned answer carries a signature time: %v", k, rec)
		}
	}
	r.sign(t)
	for _, k := range recordKinds {
		rec := r.want(t, k, "signed", "")
		if rec["signed_at"] == nil || rec["signed_seq"] != float64(4) {
			t.Fatalf("%s: signed answer lacks the head: %v", k, rec)
		}
	}
	am := r.check(t, "incident")["amendments"].([]any)
	if len(am) != 1 || am[0].(map[string]any)["state"] != "signed" || am[0].(map[string]any)["record_id"] != r.am {
		t.Fatalf("amendments = %v", am)
	}
	// A change through the app is a new entry: matches, not signed yet.
	ownerExec(t, r.e.pool, `UPDATE incidents SET status = 'resolved' WHERE id = '`+r.inc+`'`,
		`SELECT chain_append('incident', '`+r.inc+`')`)
	r.want(t, "incident", "unsigned", "")
}

func TestRecordChainEditedRecordIsAMismatch(t *testing.T) {
	r := seedRecords(t, "rec edited")
	r.sign(t)
	for _, k := range recordKinds {
		r.want(t, k, "signed", "")
		t.Logf("before the edit: %s %s", k, r.e.do("GET", r.path(k), r.user, "", nil).raw)
	}
	ownerExec(t, r.e.pool,
		`UPDATE attendance_records SET late_minutes = 99 WHERE id = '`+r.att+`'`,
		`UPDATE checkpoint_scans SET method = 'manual' WHERE id = '`+r.scanID+`'`,
		`UPDATE incidents SET description = 'nothing happened' WHERE id = '`+r.inc+`'`)
	for _, k := range recordKinds {
		r.want(t, k, "mismatch", "record_changed")
		t.Logf("after the edit: %s %s", k, r.e.do("GET", r.path(k), r.user, "", nil).raw)
	}
}

func TestRecordChainAmendmentEditedOrForged(t *testing.T) {
	r := seedRecords(t, "rec amend")
	r.sign(t)
	ownerExec(t, r.e.pool, `ALTER TABLE incident_amendments DISABLE TRIGGER USER`,
		`UPDATE incident_amendments SET reason = 'other' WHERE id = '`+r.am+`'`,
		`ALTER TABLE incident_amendments ENABLE TRIGGER USER`)
	body := r.check(t, "incident")
	am := body["amendments"].([]any)[0].(map[string]any)
	if body["state"] != "mismatch" || body["record"].(map[string]any)["state"] != "signed" || am["state"] != "mismatch" {
		t.Fatalf("edited amendment: %v", body)
	}
	// A row inserted past the application has no chain entry.
	r2 := seedRecords(t, "rec forged amend")
	r2.sign(t)
	ownerExec(t, r2.e.pool, `INSERT INTO incident_amendments (incident_id, changes, reason, amended_by)
		VALUES ('`+r2.inc+`', '{"severity": "low"}', 'x', 'admin')`)
	if body := r2.check(t, "incident"); body["state"] != "no_entry" {
		t.Fatalf("forged amendment: %v", body)
	}
}

func TestRecordChainEditedChainEntry(t *testing.T) {
	// The record and its record_hash are changed, the entry hash is left.
	r := seedRecords(t, "rec entry")
	r.sign(t)
	ownerExec(t, r.e.pool, `UPDATE checkpoint_scans SET method = 'manual' WHERE id = '`+r.scanID+`'`)
	r.tamper(t, `UPDATE record_chain SET record_hash = chain_record_hash('scan', record_id) WHERE record_id = $1`, r.scanID)
	r.want(t, "scan", "mismatch", "entry_changed")

	// The attacker also recomputes the entry hash: the next entry no longer links.
	r.tamper(t, `UPDATE record_chain SET entry_hash = chain_entry_hash(site_id, seq, kind, record_id, record_hash, prev_hash, hash_version, origin, created_at) WHERE record_id = $1`, r.scanID)
	r.want(t, "scan", "mismatch", "chain_broken")
}

func TestRecordChainRewrittenPastAgainstSignedHead(t *testing.T) {
	r := seedRecords(t, "rec rewrite")
	r.sign(t)
	// Edit the newest entry consistently, including the chain head: only the signature disagrees.
	ownerExec(t, r.e.pool, `ALTER TABLE incident_amendments DISABLE TRIGGER USER`,
		`UPDATE incident_amendments SET reason = 'rewritten' WHERE id = '`+r.am+`'`,
		`ALTER TABLE incident_amendments ENABLE TRIGGER USER`)
	r.tamper(t, `UPDATE record_chain SET record_hash = chain_record_hash('incident_amendment', record_id) WHERE record_id = $1`, r.am)
	r.tamper(t, `UPDATE record_chain SET entry_hash = chain_entry_hash(site_id, seq, kind, record_id, record_hash, prev_hash, hash_version, origin, created_at) WHERE record_id = $1`, r.am)
	r.tamper(t, `UPDATE record_chain_heads h SET last_hash = c.entry_hash FROM record_chain c WHERE c.site_id = h.site_id AND c.seq = h.last_seq AND h.site_id = $1`, r.site)
	body := r.check(t, "incident")
	am := body["amendments"].([]any)[0].(map[string]any)
	if body["state"] != "mismatch" || am["reason"] != "signed_head_mismatch" {
		t.Fatalf("rewritten past: %v", body)
	}
}

func TestRecordChainDeletedNeighbourBeforeTheHead(t *testing.T) {
	r := seedRecords(t, "rec neighbour")
	r.sign(t)
	r.tamper(t, `DELETE FROM record_chain WHERE site_id = $1 AND seq = 3`, r.site) // the incident's entry
	r.want(t, "attendance", "mismatch", "chain_broken")
	r.want(t, "scan", "mismatch", "chain_broken")
	// The incident has no entry left; its amendment lost the entry before it, so the whole is a mismatch.
	body := r.check(t, "incident")
	if body["state"] != "mismatch" || body["record"].(map[string]any)["state"] != "no_entry" {
		t.Fatalf("incident with a deleted entry: %v", body)
	}
}

func TestRecordChainTruncatedBelowTheSignedHead(t *testing.T) {
	r := seedRecords(t, "rec truncated")
	r.sign(t)
	r.tamper(t, `DELETE FROM record_chain WHERE site_id = $1 AND seq = 4`, r.site)
	r.tamper(t, `UPDATE record_chain_heads h SET last_seq = c.seq, last_hash = c.entry_hash FROM record_chain c WHERE c.site_id = h.site_id AND c.seq = 3 AND h.site_id = $1`, r.site)
	r.want(t, "scan", "mismatch", "chain_broken")
}

func TestRecordChainForgedAndMissingHeads(t *testing.T) {
	r := seedRecords(t, "rec heads")
	// A head under the real key id with a made-up signature.
	r.tamper(t, `INSERT INTO signed_heads (site_id, seq, entry_hash, signed_at, reason, key_id, signature)
		SELECT site_id, seq, entry_hash, now(), 'hourly', $2, decode(repeat('00', 64), 'hex') FROM record_chain WHERE site_id = $1 AND seq = 4`,
		r.site, pubID(r.key))
	r.want(t, "scan", "mismatch", "signature_invalid")

	// A head signed by the attacker's own key, added to the keyring: not trusted, so not checked.
	r.tamper(t, `DELETE FROM signed_heads WHERE site_id = $1`, r.site)
	evil := newKey(t)
	if err := signer.NewEpoch(context.Background(), r.e.pool, evil, "forged", time.Now()); err != nil {
		t.Fatal(err)
	}
	var hash []byte
	if err := r.e.pool.QueryRow(context.Background(), `SELECT entry_hash FROM record_chain WHERE site_id = $1 AND seq = 4`, r.site).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Microsecond)
	sig := ed25519.Sign(evil, signer.HeadPayload(r.site, 4, hash, at, pubID(evil)))
	r.tamper(t, `INSERT INTO signed_heads (site_id, seq, entry_hash, signed_at, reason, key_id, signature) VALUES ($1, 4, $2, $3, 'hourly', $4, $5)`,
		r.site, hash, at, pubID(evil), sig)
	r.want(t, "scan", "not_checked", "key_untrusted")

	// Every head removed: never "signed".
	r.tamper(t, `DELETE FROM signed_heads WHERE site_id = $1`, r.site)
	r.want(t, "scan", "unsigned", "")
}

func TestRecordChainNoSignerKey(t *testing.T) {
	r := seedRecords(t, "rec nokey")
	resetKeyring(t)
	r.want(t, "scan", "not_checked", "no_signer_key")
}

func TestRecordChainNoEntry(t *testing.T) {
	r := seedRecords(t, "rec noentry")
	r.tamper(t, `DELETE FROM record_chain WHERE record_id = $1`, r.scanID)
	rec := r.want(t, "scan", "no_entry", "")
	if rec["entry_hash"] != nil || rec["seq"] != nil || rec["chained_at"] != nil {
		t.Fatalf("no_entry carries entry data: %v", rec)
	}
}

func TestRecordChainOverdueAndBounded(t *testing.T) {
	ctx := context.Background()
	r := seedRecords(t, "rec bounded")
	got, err := chainproof.CheckRecords(ctx, r.e.pool, r.site, []chainproof.RecordRef{{Kind: "scan", ID: r.scanID}}, nil, time.Now().Add(27*time.Hour))
	if err != nil || got[0].State != chainproof.RecordUnsigned || got[0].Reason != chainproof.ReasonOverdue {
		t.Fatalf("27 h without a head: %+v %v", got, err)
	}
	old := chainproof.RecordWalkLimit
	t.Cleanup(func() { chainproof.RecordWalkLimit = old })
	r.sign(t)
	chainproof.RecordWalkLimit = 1
	r.want(t, "attendance", "not_checked", "too_far") // 3 entries to the head
	r.want(t, "incident", "signed", "")               // 1 entry to the head
}

func TestRecordChainAuthorization(t *testing.T) {
	r := seedRecords(t, "rec authz")
	e := r.e
	other := e.web(realm2, "other-admin", "admin")
	restricted := func() string {
		tok := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss": issuer + realm1, "sub": "limited", "preferred_username": "limited", "azp": "securepatrol-web", "typ": "Bearer",
			"exp": time.Now().Add(time.Hour).Unix(), "roles": []string{"admin"}, "sites": []string{uuid.NewString()},
		})
		tok.Header["kid"] = "k1"
		s, err := tok.SignedString(e.key)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}()
	for _, k := range recordKinds {
		e.expect(e.do("GET", r.path(k), other, "", nil), http.StatusNotFound, k+" other realm")
		e.expect(e.do("GET", r.path(k), restricted, "", nil), http.StatusNotFound, k+" site-limited admin of another site")
		e.expect(e.do("GET", r.path(k), e.token(realm1, "tab", "securepatrol-tablet", "device"), "", nil), http.StatusForbidden, k+" tablet")
	}
	// Same roles as the view of the record: attendance history is staff, scans and incidents are ops + client.
	hr, client := e.web(realm1, "h", "hr"), e.web(realm1, "c", "client-readonly")
	e.expect(e.do("GET", r.path("attendance"), hr, "", nil), http.StatusOK, "hr attendance")
	e.expect(e.do("GET", r.path("attendance"), client, "", nil), http.StatusForbidden, "client attendance")
	for _, k := range []string{"scan", "incident"} {
		e.expect(e.do("GET", r.path(k), client, "", nil), http.StatusOK, k+" client")
		e.expect(e.do("GET", r.path(k), hr, "", nil), http.StatusForbidden, k+" hr")
	}
	for _, p := range []string{"/attendance/", "/patrol/scans/", "/incidents/"} {
		e.expect(e.do("GET", "/api/v1"+p+uuid.NewString()+"/chain", r.user, "", nil), http.StatusNotFound, p+" unknown id")
	}
}

// pin sets the server's configured key pins (CHAIN_KEY_PINS), which live outside the database.
func (r *recordSite) pin(keys ...ed25519.PrivateKey) {
	r.e.cfg.ChainKeyPins = nil
	for _, k := range keys {
		r.e.cfg.ChainKeyPins = append(r.e.cfg.ChainKeyPins, pubID(k))
	}
}

func (r *recordSite) wantTrust(t *testing.T, kind, state, reason, trust string) {
	t.Helper()
	r.want(t, kind, state, reason)
	if got := r.check(t, kind)["trust"]; got != trust {
		t.Fatalf("%s: trust %v, want %s", kind, got, trust)
	}
}

// signerFor is a signer holding key, which must be the keyring's current key.
func signerFor(t *testing.T, key ed25519.PrivateKey) *signer.Signer {
	t.Helper()
	s, err := signer.New(rolePool(t, "sp_signer"), key, stateFile(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Bootstrap(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s
}

// forgeHead stores a head over the chain entry at seq, signed by key at `at`.
func (r *recordSite) forgeHead(t *testing.T, key ed25519.PrivateKey, seq int64, at time.Time) {
	t.Helper()
	var hash []byte
	if err := r.e.pool.QueryRow(context.Background(), `SELECT entry_hash FROM record_chain WHERE site_id = $1 AND seq = $2`, r.site, seq).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	at = at.UTC().Truncate(time.Microsecond)
	sig := ed25519.Sign(key, signer.HeadPayload(r.site, seq, hash, at, pubID(key)))
	r.tamper(t, `INSERT INTO signed_heads (site_id, seq, entry_hash, signed_at, reason, key_id, signature) VALUES ($1, $2, $3, $4, 'hourly', $5, $6)`,
		r.site, seq, hash, at, pubID(key), sig)
}

func TestRecordChainTrustNeedsAPin(t *testing.T) {
	r := seedRecords(t, "rec trust")
	r.sign(t)
	r.wantTrust(t, "scan", "signed", "", "unverified_trust")
	r.pin(r.key)
	r.wantTrust(t, "scan", "signed", "", "pinned")
}

// The database owner replaces the keyring and the heads with a key of their own.
func TestRecordChainReplacedGenesis(t *testing.T) {
	r := seedRecords(t, "rec genesis")
	r.sign(t)
	evil, _ := newSigner(t) // empties keyring and signed_heads, then makes its own genesis
	if _, err := evil.SignSite(context.Background(), r.site, "on_demand"); err != nil {
		t.Fatal(err)
	}
	r.wantTrust(t, "scan", "signed", "", "unverified_trust") // all the server can say without a pin
	r.pin(r.key)
	r.wantTrust(t, "scan", "not_checked", "key_untrusted", "pinned")
}

func TestRecordChainOldKeyAfterNewEpoch(t *testing.T) {
	ctx := context.Background()
	r := seedRecords(t, "rec epoch")
	r.sign(t)
	next := newKey(t)
	if err := signer.NewEpoch(ctx, r.e.pool, next, "compromised", time.Now()); err != nil {
		t.Fatal(err)
	}
	// Unpinned new epoch: nothing signed by the earlier key reads as signed.
	r.want(t, "scan", "not_checked", "key_untrusted")
	r.pin(r.key)
	r.want(t, "scan", "not_checked", "key_untrusted")
	// Both pinned: what the old key signed before the new epoch holds again.
	r.pin(r.key, next)
	r.wantTrust(t, "scan", "signed", "", "pinned")
	// A head the old key signs afterwards is refused.
	late := r.scan(t, r.e.pool)
	r.forgeHead(t, r.key, 5, time.Now().Add(time.Hour))
	r.scanID = late
	r.want(t, "scan", "mismatch", "signature_invalid")
}

func TestRecordChainRotationRetiresTheOldKey(t *testing.T) {
	r := seedRecords(t, "rec rotation")
	r.sign(t)
	next := newKey(t)
	if err := signer.Rotate(context.Background(), r.e.pool, r.key, next, time.Now()); err != nil {
		t.Fatal(err)
	}
	r.pin(r.key) // the handover is followed from the pinned key
	r.scanID = r.scan(t, r.e.pool)
	if _, err := signerFor(t, next).SignSite(context.Background(), r.site, "on_demand"); err != nil {
		t.Fatal(err)
	}
	r.wantTrust(t, "scan", "signed", "", "pinned")
	r.scanID = r.scan(t, r.e.pool)
	r.forgeHead(t, r.key, 6, time.Now().Add(time.Hour))
	r.want(t, "scan", "mismatch", "signature_invalid")
}

// An override adds entry 5; the attacker puts the old values back and removes it.
func rolledBack(t *testing.T, name string, signAfter bool, later int) *recordSite {
	t.Helper()
	r := seedRecords(t, name)
	r.sign(t) // head at 4 covers the scan's first entry (seq 2)
	ownerExec(t, r.e.pool, `UPDATE checkpoint_scans SET method = 'manual' WHERE id = '`+r.scanID+`'`,
		`SELECT chain_append('scan', '`+r.scanID+`')`)
	for range later {
		r.incident(t, r.e.pool)
	}
	if signAfter {
		r.sign(t)
	}
	ownerExec(t, r.e.pool, `UPDATE checkpoint_scans SET method = 'qr' WHERE id = '`+r.scanID+`'`)
	r.tamper(t, `DELETE FROM record_chain WHERE site_id = $1 AND seq = 5`, r.site)
	return r
}

func TestRecordChainRollbackOfALaterEntry(t *testing.T) {
	t.Run("signed, tip left", func(t *testing.T) {
		rolledBack(t, "rec rollback a", true, 0).want(t, "scan", "mismatch", "chain_broken")
	})
	t.Run("signed, tip moved back", func(t *testing.T) {
		r := rolledBack(t, "rec rollback b", true, 0)
		r.tamper(t, `UPDATE record_chain_heads h SET last_seq = c.seq, last_hash = c.entry_hash FROM record_chain c WHERE c.site_id = h.site_id AND c.seq = 4 AND h.site_id = $1`, r.site)
		r.want(t, "scan", "mismatch", "chain_broken")
	})
	t.Run("unsigned, later entries follow", func(t *testing.T) {
		rolledBack(t, "rec rollback c", false, 1).want(t, "scan", "mismatch", "chain_broken")
	})
}

func TestRecordChainNewestHeadMustMatch(t *testing.T) {
	r := seedRecords(t, "rec newest")
	r.sign(t)
	r.scan(t, r.e.pool)
	r.sign(t) // newest head at 5, past the head that covers the first scan
	// Rewrite entry 5 consistently, tip included: only the newest signature disagrees.
	r.tamper(t, `UPDATE record_chain SET created_at = created_at + interval '1 second' WHERE site_id = $1 AND seq = 5`, r.site)
	r.tamper(t, `UPDATE record_chain SET entry_hash = chain_entry_hash(site_id, seq, kind, record_id, record_hash, prev_hash, hash_version, origin, created_at) WHERE site_id = $1 AND seq = 5`, r.site)
	r.tamper(t, `UPDATE record_chain_heads h SET last_hash = c.entry_hash FROM record_chain c WHERE c.site_id = h.site_id AND c.seq = 5 AND h.site_id = $1`, r.site)
	r.want(t, "scan", "mismatch", "signed_head_mismatch")
}

func TestRecordChainCountsEntries(t *testing.T) {
	r := seedRecords(t, "rec entries")
	if got := r.want(t, "scan", "unsigned", "")["entries"]; got != float64(1) {
		t.Fatalf("entries = %v, want 1", got)
	}
	// An edit that is chained again reads as matching; the count shows it happened.
	ownerExec(t, r.e.pool, `UPDATE checkpoint_scans SET method = 'manual' WHERE id = '`+r.scanID+`'`,
		`SELECT chain_append('scan', '`+r.scanID+`')`)
	r.sign(t)
	if got := r.want(t, "scan", "signed", "")["entries"]; got != float64(2) {
		t.Fatalf("entries = %v, want 2", got)
	}
}

func TestRecordChainIsRateLimitedAndHasADeadline(t *testing.T) {
	r := seedRecords(t, "rec limits")
	old := handler.ChainLimits
	t.Cleanup(func() { handler.ChainLimits = old })
	handler.ChainLimits.RecordPerUserPerMinute = 2
	r.check(t, "scan")
	r.check(t, "scan")
	res := r.e.expect(r.e.do("GET", r.path("scan"), r.user, "", nil), http.StatusTooManyRequests, "third check in a minute")
	if res.str("code") != "verify_busy" {
		t.Fatalf("code = %s", res.str("code"))
	}
	handler.ChainLimits.RecordPerUserPerMinute = 1000
	handler.ChainLimits.RecordTimeout = time.Nanosecond
	res = r.e.expect(r.e.do("GET", r.path("scan"), r.user, "", nil), http.StatusBadRequest, "past the deadline")
	if res.str("code") != "verify_too_large" {
		t.Fatalf("code = %s", res.str("code"))
	}
}

// Both epochs are pinned; the database owner removes the new epoch from the
// keyring and signs with the stolen old key.
func TestRecordChainPinnedKeyMissingFromTheKeyring(t *testing.T) {
	setup := func(t *testing.T, name string) (*recordSite, ed25519.PrivateKey) {
		r := seedRecords(t, name)
		r.sign(t)
		next := newKey(t)
		if err := signer.NewEpoch(context.Background(), r.e.pool, next, "compromised", time.Now()); err != nil {
			t.Fatal(err)
		}
		r.pin(r.key, next)
		r.tamper(t, `DELETE FROM keyring WHERE kind = 'new_epoch'`)
		return r, next
	}
	stolen := func(t *testing.T, r *recordSite) {
		r.scanID = r.scan(t, r.e.pool)
		r.forgeHead(t, r.key, 5, time.Now())
		r.wantTrust(t, "scan", "not_checked", "key_untrusted", "pinned")
	}
	t.Run("row deleted", func(t *testing.T) {
		r, _ := setup(t, "rec missing pin")
		r.want(t, "attendance", "not_checked", "key_untrusted")
		stolen(t, r)
	})
	t.Run("junk row under the pinned id", func(t *testing.T) {
		r, next := setup(t, "rec junk pin")
		r.tamper(t, `INSERT INTO keyring (key_id, epoch, kind, public_key, reason, created_at, new_key_sig)
			VALUES ($1, 2, 'new_epoch', decode(repeat('11', 32), 'hex'), 'junk', now(), decode(repeat('00', 64), 'hex'))`, pubID(next))
		stolen(t, r)
	})
}

// A typo in CHAIN_KEY_PINS must not read as unpinned or as signed.
func TestRecordChainMalformedPinFailsClosed(t *testing.T) {
	r := seedRecords(t, "rec typo")
	r.sign(t)
	r.e.cfg.ChainKeyPins = []string{pubID(r.key)[:63]}
	r.wantTrust(t, "scan", "not_checked", "key_untrusted", "pinned")
}
