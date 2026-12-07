package chainproof

import (
	"cmp"
	"context"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/securepatrol/backend/internal/signer"
)

// The check of one record (TAQ-60, D-086), for the record's detail view. It is
// the server checking its own data, not independent proof.
//
// For each record it looks at the record, its newest chain entry, the entry
// before it and the links up to the first signed head at or after the entry (or
// to the chain's end when nothing there is signed). Site-wide it checks that no
// entry after the oldest of them is missing, that the chain's end is intact and
// that the newest signed head still matches the chain. It does NOT see damage
// further back, a deleted amendment, or a rollback of entries that no head ever
// signed when the chain's end is moved back with them. Only a full check does.
//
// pins are the signer key fingerprints in the server's configuration, outside
// the database. Without them the keyring in the database vouches for itself.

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
	ReasonKeyUntrusted  = "key_untrusted"        // not_checked: a head's key is not trusted: not reached from a pin, or older than an unpinned new epoch
	ReasonTooFar        = "too_far"              // not_checked: more than RecordWalkLimit entries to walk
	ReasonOverdue       = "overdue"              // unsigned, for longer than the signer should take
)

// RecordWalkLimit bounds the links walked in one request; tests lower it.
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
	// Entries is how many chain entries name the record: more than one means it changed after it was first chained.
	Entries   int        `json:"entries,omitempty"`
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

// RecordRef names a record to check.
type RecordRef struct{ Kind, ID string }

type siteCheck struct {
	ctx    context.Context
	db     Querier
	siteID string

	rows     map[int64]chainRow // entries read so far, each once
	walkedTo int64
	walked   int64

	tipSeq       int64
	broken       bool // an entry after the oldest record is gone, or the chain's end does not hold
	keys         int
	trust        *signer.Trust
	retiredEpoch map[string]bool // keys older than a new epoch that is not pinned
	newest       verdict         // the newest signed head against the chain; zero without one
	missingPin   verdict         // not_checked when a configured pin is not in the keyring
}

type verdict struct {
	state, reason string
	signedAt      *time.Time
}

// CheckRecords checks records of one site, in the order given. Call it in one
// repeatable-read transaction, so a concurrent write is not seen half. The
// caller has already established that the records exist and belong to the site.
func CheckRecords(ctx context.Context, db Querier, siteID string, refs []RecordRef, pins []string, now time.Time) ([]RecordCheck, error) {
	c := &siteCheck{ctx: ctx, db: db, siteID: strings.ToLower(siteID), rows: map[int64]chainRow{}}
	out := make([]RecordCheck, len(refs))
	entries := make([]chainRow, len(refs))
	var pending []int // records that match their entry: the chain decides
	for i, ref := range refs {
		out[i] = RecordCheck{Kind: ref.Kind, RecordID: ref.ID}
		matches, err := c.record(ref, &out[i], &entries[i])
		if err != nil {
			return nil, err
		}
		if matches {
			pending = append(pending, i)
		}
	}
	if len(pending) == 0 {
		return out, nil
	}
	slices.SortFunc(pending, func(a, b int) int { return cmp.Compare(entries[a].Seq, entries[b].Seq) })
	if err := c.site(entries[pending[0]].Seq, pins); err != nil {
		return nil, err
	}
	for _, i := range pending {
		if err := c.chain(entries[i], &out[i], now); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// record compares the live record with its newest entry. false: decided here.
func (c *siteCheck) record(ref RecordRef, out *RecordCheck, e *chainRow) (bool, error) {
	var n int
	err := c.db.QueryRow(c.ctx, `SELECT `+chainRowCols+`, count(*) OVER () FROM record_chain
		WHERE kind = $2 AND record_id = $3::uuid AND site_id = $1::uuid ORDER BY seq DESC LIMIT 1`, c.siteID, ref.Kind, ref.ID).
		Scan(&e.Seq, &e.Kind, &e.RecordID, &e.RecordHash, &e.PrevHash, &e.EntryHash, &e.HashVersion, &e.Origin, &e.at, &n)
	if errors.Is(err, pgx.ErrNoRows) {
		out.State = RecordNoEntry
		return false, nil
	}
	if err != nil {
		return false, err
	}
	e.CreatedAt = e.at.UTC().Format(tsLayout)
	at := e.at.UTC()
	out.Seq, out.EntryHash, out.ChainedAt, out.Origin, out.Entries = e.Seq, e.EntryHash, &at, e.Origin, n

	var live *string
	if err := c.db.QueryRow(c.ctx, `SELECT encode(chain_record_hash($1, $2::uuid), 'hex')`, ref.Kind, ref.ID).Scan(&live); err != nil {
		return false, err
	}
	switch {
	case live == nil || *live != e.RecordHash:
		out.State, out.Reason = RecordMismatch, ReasonRecordChanged
	case !e.holds(c.siteID):
		out.State, out.Reason = RecordMismatch, ReasonEntryChanged
	default:
		return true, nil
	}
	return false, nil
}

// site loads what every record of the request shares: the chain's end, the
// keys, the newest signed head, and whether entries after oldest are missing.
func (c *siteCheck) site(oldest int64, pins []string) error {
	var tipHash string
	err := c.db.QueryRow(c.ctx, `SELECT last_seq, encode(last_hash, 'hex') FROM record_chain_heads WHERE site_id = $1::uuid`, c.siteID).Scan(&c.tipSeq, &tipHash)
	if errors.Is(err, pgx.ErrNoRows) {
		c.broken = true
	} else if err != nil {
		return err
	}
	var after int64
	if err := c.db.QueryRow(c.ctx, `SELECT count(*) FROM record_chain WHERE site_id = $1::uuid AND seq > $2`, c.siteID, oldest).Scan(&after); err != nil {
		return err
	}
	if !c.broken {
		tip, ok, err := c.at(c.tipSeq)
		if err != nil {
			return err
		}
		c.broken = after != c.tipSeq-oldest || !ok || tip.EntryHash != tipHash
	}

	if err := c.keyring(pins); err != nil {
		return err
	}
	var newest *int64
	if err := c.db.QueryRow(c.ctx, `SELECT max(seq) FROM signed_heads WHERE site_id = $1::uuid`, c.siteID).Scan(&newest); err != nil {
		return err
	}
	if newest != nil && c.keys > 0 {
		c.newest, err = c.judge(*newest)
	}
	return err
}

func (c *siteCheck) keyring(pins []string) error {
	ks, err := (&Bundle{}).withKeyring(c.ctx, c.db)
	if err != nil {
		return err
	}
	ring := make([]signer.KeyringEntry, 0, len(ks.Keyring))
	unpinnedEpoch := 0
	for _, k := range ks.Keyring {
		e, err := k.toSigner()
		if err != nil {
			return err
		}
		ring = append(ring, e)
		if e.Kind == signer.KindNewEpoch && !slices.Contains(pins, e.KeyID) {
			unpinnedEpoch = max(unpinnedEpoch, e.Epoch)
		}
	}
	c.keys, c.trust, c.retiredEpoch = len(ring), signer.NewTrust(ring, pins), map[string]bool{}
	// Every pin must be a key the keyring vouches for. A missing one means a row
	// was removed (a new epoch, with the old key then signing again) or the pin
	// is wrong, so nothing can read as signed.
	for _, p := range pins {
		if !c.trust.Trusted(p) {
			c.missingPin = verdict{state: RecordNotChecked, reason: ReasonKeyUntrusted}
		}
	}
	for _, e := range ring {
		// D-077: an unpinned new epoch does not retire the old key for the
		// verifier, but that key may be the compromised one, so it cannot
		// make a record read as signed.
		c.retiredEpoch[e.KeyID] = e.Epoch < unpinnedEpoch
	}
	return nil
}

// at reads one entry; ok is false when it is gone.
func (c *siteCheck) at(seq int64) (chainRow, bool, error) {
	if r, ok := c.rows[seq]; ok {
		return r, true, nil
	}
	r, err := scanChainRow(c.db.QueryRow(c.ctx, `SELECT `+chainRowCols+` FROM record_chain WHERE site_id = $1::uuid AND seq = $2`, c.siteID, seq))
	if errors.Is(err, pgx.ErrNoRows) {
		return r, false, nil
	}
	if err != nil {
		return r, false, err
	}
	c.rows[seq] = r
	return r, true, nil
}

// chain decides a record whose entry matches it.
func (c *siteCheck) chain(e chainRow, out *RecordCheck, now time.Time) error {
	state := func(s, reason string) error {
		out.State, out.Reason = s, reason
		return nil
	}
	prev := hex.EncodeToString(Genesis(c.siteID))
	if e.Seq > 1 {
		before, ok, err := c.at(e.Seq - 1)
		if err != nil {
			return err
		}
		if !ok {
			return state(RecordMismatch, ReasonChainBroken)
		}
		prev = before.EntryHash
	}
	if e.PrevHash != prev {
		return state(RecordMismatch, ReasonChainBroken)
	}

	// The end of the walk: the first signed seq at or after the entry, else the chain's end.
	var headSeq *int64
	if err := c.db.QueryRow(c.ctx, `SELECT min(seq) FROM signed_heads WHERE site_id = $1::uuid AND seq >= $2`, c.siteID, e.Seq).Scan(&headSeq); err != nil {
		return err
	}
	end := c.tipSeq
	if headSeq != nil {
		end = *headSeq
	}
	tooFar, linked, err := c.walk(e, end)
	if err != nil {
		return err
	}
	switch {
	case c.broken || (!tooFar && !linked):
		return state(RecordMismatch, ReasonChainBroken)
	case tooFar:
		return state(RecordNotChecked, ReasonTooFar)
	case c.keys == 0:
		return state(RecordNotChecked, ReasonNoSignerKey)
	}

	var covering verdict
	if headSeq != nil {
		if covering, err = c.judge(*headSeq); err != nil {
			return err
		}
	}
	for _, want := range []string{RecordMismatch, RecordNotChecked} {
		for _, v := range []verdict{covering, c.newest, c.missingPin} {
			if v.state == want {
				return state(v.state, v.reason)
			}
		}
	}
	if headSeq != nil {
		out.SignedSeq, out.SignedAt = *headSeq, covering.signedAt
		return state(RecordSigned, "")
	}
	if now.Sub(e.at) > signOverdue {
		return state(RecordUnsigned, ReasonOverdue)
	}
	return state(RecordUnsigned, "")
}

// walk checks the links from e up to seq end. Entries are read once per
// request, and no more than RecordWalkLimit of them in all.
func (c *siteCheck) walk(e chainRow, end int64) (tooFar, linked bool, err error) {
	if from := max(e.Seq, c.walkedTo); end > from {
		if c.walked+end-from > RecordWalkLimit {
			return true, false, nil
		}
		rows, err := c.db.Query(c.ctx, `SELECT `+chainRowCols+` FROM record_chain
			WHERE site_id = $1::uuid AND seq > $2 AND seq <= $3 ORDER BY seq`, c.siteID, from, end)
		if err != nil {
			return false, false, err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanChainRow(rows)
			if err != nil {
				return false, false, err
			}
			c.rows[r.Seq] = r
		}
		if err := rows.Err(); err != nil {
			return false, false, err
		}
		c.walked, c.walkedTo = c.walked+end-from, end
	}
	last := e
	for seq := e.Seq + 1; seq <= end; seq++ {
		n, ok := c.rows[seq]
		if !ok || n.PrevHash != last.EntryHash || !n.holds(c.siteID) {
			return false, false, nil
		}
		last = n
	}
	return false, last.Seq == end, nil
}

// judge checks the signed heads at seq against the chain entry there.
func (c *siteCheck) judge(seq int64) (verdict, error) {
	entry, ok, err := c.at(seq)
	if err != nil {
		return verdict{}, err
	}
	rows, err := c.db.Query(c.ctx, `SELECT seq, encode(entry_hash, 'hex'), signed_at, key_id, signature
		FROM signed_heads WHERE site_id = $1::uuid AND seq = $2 ORDER BY id`, c.siteID, seq)
	if err != nil {
		return verdict{}, err
	}
	defer rows.Close()
	var good *time.Time
	var gone, other, bad bool
	for rows.Next() {
		h := signer.SignedHead{SiteID: c.siteID}
		var hash string
		if err := rows.Scan(&h.Seq, &hash, &h.SignedAt, &h.KeyID, &h.Signature); err != nil {
			return verdict{}, err
		}
		if h.EntryHash, err = hex.DecodeString(hash); err != nil {
			return verdict{}, err
		}
		switch {
		case !c.trust.Trusted(h.KeyID):
		case c.trust.HeadProblem(h) != "":
			bad = true
		case !ok:
			gone = true
		case hash != entry.EntryHash:
			other = true
		case !c.retiredEpoch[h.KeyID]:
			signedAt := h.SignedAt.UTC()
			good = &signedAt
		}
	}
	switch {
	case rows.Err() != nil:
		return verdict{}, rows.Err()
	case gone:
		return verdict{state: RecordMismatch, reason: ReasonChainBroken}, nil
	case other:
		return verdict{state: RecordMismatch, reason: ReasonHeadMismatch}, nil
	case bad:
		return verdict{state: RecordMismatch, reason: ReasonBadSignature}, nil
	case good != nil:
		return verdict{state: RecordSigned, signedAt: good}, nil
	}
	return verdict{state: RecordNotChecked, reason: ReasonKeyUntrusted}, nil
}
