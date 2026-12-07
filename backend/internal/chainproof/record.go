package chainproof

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/securepatrol/backend/internal/signer"
)

// The check of one record (TAQ-60, D-086), for the record's detail view. It is
// the server checking its own data with its own keyring, not independent proof.
//
// It looks at the record, its newest chain entry, the entry before it, and the
// links up to the first signed head at or after the entry (or to the chain's
// end when nothing there is signed). It does NOT see damage further back, or
// after that head: e.g. a later entry of this record deleted and the record put
// back, or a deleted amendment. Only a full check (Verify) does.

// States of one record.
const (
	RecordSigned     = "signed"      // matches its newest entry, which a verifying signed head covers
	RecordUnsigned   = "unsigned"    // matches, no signed head covers it yet
	RecordMismatch   = "mismatch"    // the record, the chain or a signed head disagree
	RecordNoEntry    = "no_entry"    // the record is in no chain entry
	RecordNotChecked = "not_checked" // could not be decided; never a success
)

// Reasons of a state.
const (
	ReasonRecordChanged = "record_changed"       // mismatch: the record differs from its newest entry
	ReasonEntryChanged  = "entry_changed"        // mismatch: the entry differs from its own hash
	ReasonChainBroken   = "chain_broken"         // mismatch: a link, or an entry up to the head, is gone or changed
	ReasonHeadMismatch  = "signed_head_mismatch" // mismatch: a validly signed head names another hash
	ReasonBadSignature  = "signature_invalid"    // mismatch: a head under a trusted key does not verify
	ReasonNoSignerKey   = "no_signer_key"        // not_checked: the keyring is empty
	ReasonKeyUntrusted  = "key_untrusted"        // not_checked: the head's key is not one this server trusts unpinned
	ReasonTooFar        = "too_far"              // not_checked: more than RecordWalkLimit entries to the head
	ReasonOverdue       = "overdue"              // unsigned, for longer than the signer should take
)

// RecordWalkLimit bounds the entries read for one record; tests lower it.
var RecordWalkLimit = int64(20_000)

// signOverdue is the verifier's default --max-age.
const signOverdue = 26 * time.Hour

// RecordCheck is the state of one record. The entry fields are empty without an
// entry; the Signed fields are set only for RecordSigned.
type RecordCheck struct {
	Kind      string     `json:"kind"`
	RecordID  string     `json:"record_id"`
	State     string     `json:"state"`
	Reason    string     `json:"reason,omitempty"`
	Seq       int64      `json:"seq,omitempty"`
	EntryHash string     `json:"entry_hash,omitempty"`
	ChainedAt *time.Time `json:"chained_at,omitempty"`
	Origin    string     `json:"origin,omitempty"`
	SignedSeq int64      `json:"signed_seq,omitempty"`
	SignedAt  *time.Time `json:"signed_at,omitempty"`
}

var stateRank = map[string]int{RecordSigned: 0, RecordUnsigned: 1, RecordNotChecked: 2, RecordNoEntry: 3, RecordMismatch: 4}

// WorstState is the state to show for several records shown as one.
func WorstState(checks ...RecordCheck) string {
	worst := RecordSigned
	for _, c := range checks {
		if stateRank[c.State] > stateRank[worst] {
			worst = c.State
		}
	}
	return worst
}

type chainRow struct {
	Entry
	at time.Time
}

const chainRowCols = `seq, kind, record_id::text, encode(record_hash, 'hex'), encode(prev_hash, 'hex'),
	encode(entry_hash, 'hex'), hash_version, origin, created_at`

func scanChainRow(row pgx.Row) (chainRow, error) {
	var r chainRow
	err := row.Scan(&r.Seq, &r.Kind, &r.RecordID, &r.RecordHash, &r.PrevHash, &r.EntryHash, &r.HashVersion, &r.Origin, &r.at)
	r.CreatedAt = r.at.UTC().Format(tsLayout)
	return r, err
}

// holds says that the entry's content still gives its hash.
func (r chainRow) holds(siteID string) bool {
	h, err := EntryHash(siteID, r.Entry)
	return err == nil && hex.EncodeToString(h) == r.EntryHash
}

// CheckRecord checks one record of a site. Call it in one repeatable-read
// transaction, so a concurrent write is not seen half. The caller has already
// established that the record exists and belongs to the site.
func CheckRecord(ctx context.Context, db Querier, siteID, kind, recordID string, now time.Time) (RecordCheck, error) {
	out := RecordCheck{Kind: kind, RecordID: recordID}
	siteID = strings.ToLower(siteID)
	state := func(s, reason string) (RecordCheck, error) {
		out.State, out.Reason = s, reason
		return out, nil
	}

	e, err := scanChainRow(db.QueryRow(ctx, `SELECT `+chainRowCols+` FROM record_chain
		WHERE kind = $2 AND record_id = $3::uuid AND site_id = $1::uuid ORDER BY seq DESC LIMIT 1`, siteID, kind, recordID))
	if errors.Is(err, pgx.ErrNoRows) {
		return state(RecordNoEntry, "")
	}
	if err != nil {
		return out, err
	}
	at := e.at.UTC()
	out.Seq, out.EntryHash, out.ChainedAt, out.Origin = e.Seq, e.EntryHash, &at, e.Origin

	var live *string
	if err := db.QueryRow(ctx, `SELECT encode(chain_record_hash($1, $2::uuid), 'hex')`, kind, recordID).Scan(&live); err != nil {
		return out, err
	}
	if live == nil || *live != e.RecordHash {
		return state(RecordMismatch, ReasonRecordChanged)
	}
	if !e.holds(siteID) {
		return state(RecordMismatch, ReasonEntryChanged)
	}
	prev := hex.EncodeToString(Genesis(siteID))
	if e.Seq > 1 {
		err := db.QueryRow(ctx, `SELECT encode(entry_hash, 'hex') FROM record_chain WHERE site_id = $1::uuid AND seq = $2`, siteID, e.Seq-1).Scan(&prev)
		if errors.Is(err, pgx.ErrNoRows) {
			return state(RecordMismatch, ReasonChainBroken)
		}
		if err != nil {
			return out, err
		}
	}
	if e.PrevHash != prev {
		return state(RecordMismatch, ReasonChainBroken)
	}

	// The end of the walk: the first signed seq at or after the entry, else the chain's end.
	var headSeq *int64
	if err := db.QueryRow(ctx, `SELECT min(seq) FROM signed_heads WHERE site_id = $1::uuid AND seq >= $2`, siteID, e.Seq).Scan(&headSeq); err != nil {
		return out, err
	}
	var tipSeq int64
	var tipHash string
	err = db.QueryRow(ctx, `SELECT last_seq, encode(last_hash, 'hex') FROM record_chain_heads WHERE site_id = $1::uuid`, siteID).Scan(&tipSeq, &tipHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return state(RecordMismatch, ReasonChainBroken)
	}
	if err != nil {
		return out, err
	}
	end := tipSeq
	if headSeq != nil {
		end = *headSeq
	}
	if end-e.Seq > RecordWalkLimit {
		return state(RecordNotChecked, ReasonTooFar)
	}

	last, broken, err := walk(ctx, db, siteID, e, end)
	if err != nil {
		return out, err
	}
	if broken {
		return state(RecordMismatch, ReasonChainBroken)
	}

	var keys int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM keyring`).Scan(&keys); err != nil {
		return out, err
	}
	if headSeq == nil {
		switch {
		case last.Seq != tipSeq || last.EntryHash != tipHash:
			return state(RecordMismatch, ReasonChainBroken)
		case keys == 0:
			return state(RecordNotChecked, ReasonNoSignerKey)
		case now.Sub(at) > signOverdue:
			return state(RecordUnsigned, ReasonOverdue)
		}
		return state(RecordUnsigned, "")
	}
	if keys == 0 {
		return state(RecordNotChecked, ReasonNoSignerKey)
	}
	return checkHeads(ctx, db, siteID, *headSeq, last, out)
}

// walk follows the links from e up to seq end, and returns the last entry that
// held. broken: an entry in between is gone, changed or does not link.
func walk(ctx context.Context, db Querier, siteID string, e chainRow, end int64) (chainRow, bool, error) {
	last := e
	rows, err := db.Query(ctx, `SELECT `+chainRowCols+` FROM record_chain
		WHERE site_id = $1::uuid AND seq > $2 AND seq <= $3 ORDER BY seq`, siteID, e.Seq, end)
	if err != nil {
		return last, false, err
	}
	defer rows.Close()
	for rows.Next() {
		n, err := scanChainRow(rows)
		if err != nil {
			return last, false, err
		}
		if n.Seq != last.Seq+1 || n.PrevHash != last.EntryHash || !n.holds(siteID) {
			return last, true, nil
		}
		last = n
	}
	if err := rows.Err(); err != nil {
		return last, false, err
	}
	return last, last.Seq < end, nil
}

// checkHeads judges the signed heads at headSeq against the entry there.
func checkHeads(ctx context.Context, db Querier, siteID string, headSeq int64, at chainRow, out RecordCheck) (RecordCheck, error) {
	ks, err := (&Bundle{}).withKeyring(ctx, db)
	if err != nil {
		return out, err
	}
	ring := make([]signer.KeyringEntry, 0, len(ks.Keyring))
	for _, k := range ks.Keyring {
		e, err := k.toSigner()
		if err != nil {
			return out, err
		}
		ring = append(ring, e)
	}
	// No pins: the server has none, which is why this is not independent proof.
	trust := signer.NewTrust(ring, nil)

	rows, err := db.Query(ctx, `SELECT seq, encode(entry_hash, 'hex'), signed_at, key_id, signature
		FROM signed_heads WHERE site_id = $1::uuid AND seq = $2 ORDER BY id`, siteID, headSeq)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var good *time.Time
	var other, bad bool
	for rows.Next() {
		h := signer.SignedHead{SiteID: siteID}
		var hash string
		if err := rows.Scan(&h.Seq, &hash, &h.SignedAt, &h.KeyID, &h.Signature); err != nil {
			return out, err
		}
		if h.EntryHash, err = hex.DecodeString(hash); err != nil {
			return out, err
		}
		switch {
		case !trust.Trusted(h.KeyID):
		case trust.HeadProblem(h) != "":
			bad = true
		case hash != at.EntryHash:
			other = true
		default:
			signedAt := h.SignedAt.UTC()
			good = &signedAt
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	switch {
	case other:
		out.State, out.Reason = RecordMismatch, ReasonHeadMismatch
	case bad:
		out.State, out.Reason = RecordMismatch, ReasonBadSignature
	case good != nil:
		out.State, out.SignedSeq, out.SignedAt = RecordSigned, headSeq, good
	default:
		out.State, out.Reason = RecordNotChecked, ReasonKeyUntrusted
	}
	return out, nil
}
