package signer

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestKeyFileIs0400AndNeverOverwritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "signer.key")
	pub, err := GenerateKeyFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o400 {
		t.Fatalf("key mode = %v, want 0400", st.Mode().Perm())
	}
	if _, err := GenerateKeyFile(path); err == nil {
		t.Fatal("an existing key was overwritten")
	}
	k, err := LoadKeyFile(path)
	if err != nil || !pub.Equal(pubOf(k)) {
		t.Fatalf("load: %v", err)
	}
	if err := os.Chmod(path, 0o440); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadKeyFile(path); err == nil {
		t.Fatal("a group-readable key file was accepted")
	}
}

func TestDueReason(t *testing.T) {
	jkt := time.FixedZone("WIB", 7*3600)
	at := func(h, m int) time.Time { return time.Date(2026, 11, 26, h, m, 0, 0, jkt) }
	seq := func(n int64) *int64 { return &n }
	for _, c := range []struct {
		name string
		now  time.Time
		head int64
		last *int64
		when time.Time
		want string
	}{
		{"never signed", at(10, 0), 5, nil, time.Time{}, ReasonHourly},
		{"head did not move", at(23, 59), 5, seq(5), at(1, 0), ""},
		{"moved, signed 30 min ago", at(10, 30), 6, seq(5), at(10, 0), ""},
		{"moved, signed an hour ago", at(11, 0), 6, seq(5), at(10, 0), ReasonHourly},
		{"moved, signed before local midnight", at(0, 1), 6, seq(5), at(23, 30).AddDate(0, 0, -1), ReasonDayEnd},
	} {
		if got := dueReason(c.now, jkt, c.head, c.last, c.when); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func key(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestKeyringTrust(t *testing.T) {
	now := time.Now()
	a, b, evil := key(t), key(t), key(t)
	idA, idB := KeyID(pubOf(a)), KeyID(pubOf(b))
	genesis := newEntry(KindGenesis, 1, a, "", "", now)
	rot := newEntry(KindRotation, 1, b, idA, "", now)
	rot.PrevKeySig = ed25519.Sign(a, rot.payload())

	trust := verifyKeyring([]KeyringEntry{genesis, rot}, nil)
	if !trust[idA].trusted || !trust[idB].trusted {
		t.Fatalf("honest handover not trusted: %+v %+v", trust[idA], trust[idB])
	}
	if trust[idA].retiredAt.IsZero() {
		t.Fatal("rotated-out key is not retired")
	}

	// The new key alone cannot take over: the handover signature must come from the old key.
	forged := newEntry(KindRotation, 1, evil, idA, "", now)
	forged.PrevKeySig = ed25519.Sign(evil, forged.payload())
	if tr := verifyKeyring([]KeyringEntry{genesis, forged}, nil); tr[KeyID(pubOf(evil))].trusted {
		t.Fatal("rotation without the old key's signature was trusted")
	}
	// A new epoch needs a pin; a pinned genesis alone is not enough.
	epoch := newEntry(KindNewEpoch, 2, evil, idA, "leaked", now)
	idE := KeyID(pubOf(evil))
	if verifyKeyring([]KeyringEntry{genesis, epoch}, []string{idA})[idE].trusted {
		t.Fatal("new epoch trusted without a pin")
	}
	if !verifyKeyring([]KeyringEntry{genesis, epoch}, []string{idA, idE})[idE].trusted {
		t.Fatal("pinned new epoch not trusted")
	}
	// A swapped public key under a known key id is rejected.
	tampered := genesis
	tampered.PublicKey = pubOf(evil)
	if verifyKeyring([]KeyringEntry{tampered}, nil)[idA].trusted {
		t.Fatal("tampered keyring entry trusted")
	}
}

func TestHighWaterSurvivesARestartAndRefusesDamage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hw.jsonl")
	hw, err := LoadHighWater(path)
	if err != nil {
		t.Fatal(err)
	}
	h := SignedHead{SiteID: "6f1c0a52-0a8c-4a39-8f0e-0e8f2f3f0001", Seq: 7, EntryHash: make([]byte, 32), SignedAt: time.Now().UTC().Truncate(time.Microsecond), Reason: ReasonHourly, KeyID: "k", Signature: make([]byte, 64)}
	if err := hw.Append(h); err != nil {
		t.Fatal(err)
	}
	again, err := LoadHighWater(path)
	if err != nil || len(again.Heads()) != 1 || again.Heads()[0].Seq != 7 || !again.Heads()[0].SignedAt.Equal(h.SignedAt) {
		t.Fatalf("reload: %+v %v", again, err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, want 0600", st.Mode().Perm())
	}
	// A torn last line (crash in the middle of an append) is ignored. Loading
	// does not touch the file; only RepairTornTail (the signer's startup) cuts it.
	f, _ := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
	_, _ = f.WriteString(`{"site_id":"x","seq":8,"entry_ha`)
	_ = f.Close()
	before, _ := os.ReadFile(path)
	torn, err := LoadHighWater(path)
	if err != nil || len(torn.Heads()) != 1 || !torn.TornTail() {
		t.Fatalf("torn last line: %v %v, want the first head only", torn, err)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Fatal("a read-only load truncated the file")
	}
	h.Seq = 9
	if err := torn.Append(h); err == nil {
		t.Fatal("append onto a torn file was accepted before the repair")
	}
	if err := torn.RepairTornTail(); err != nil {
		t.Fatal(err)
	}
	if err := torn.Append(h); err != nil {
		t.Fatal(err)
	}
	if reloaded, err := LoadHighWater(path); err != nil || len(reloaded.Heads()) != 2 || reloaded.TornTail() {
		t.Fatalf("after appending to a repaired file: %v %v, want 2 heads", reloaded, err)
	}
	if err := os.WriteFile(path, []byte("{not json}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadHighWater(path); err == nil {
		t.Fatal("a damaged record was accepted")
	}
}

func TestHeadPayloadIsCanonicalForTheSiteID(t *testing.T) {
	a := HeadPayload("6F1C0A52-0A8C-4A39-8F0E-0E8F2F3F0001", 1, []byte{1}, time.Unix(0, 0), "k")
	b := HeadPayload("6f1c0a52-0a8c-4a39-8f0e-0e8f2f3f0001", 1, []byte{1}, time.Unix(0, 0), "k")
	if string(a) != string(b) {
		t.Fatal("payload depends on the case of the site id")
	}
	if _, err := canonSite("6F1C0A52-0A8C-4A39-8F0E-0E8F2F3F0001"); err != nil {
		t.Fatal(err)
	}
	if _, err := canonSite("6f1c0a520a8c4a398f0e0e8f2f3f0001"); err == nil {
		t.Fatal("non-hyphenated uuid accepted")
	}
}

func TestKeyringForkAndPinnedReachability(t *testing.T) {
	now := time.Now()
	a, b, c := key(t), key(t), key(t)
	idA, idB, idC := KeyID(pubOf(a)), KeyID(pubOf(b)), KeyID(pubOf(c))
	genesis := newEntry(KindGenesis, 1, a, "", "", now)
	rb := newEntry(KindRotation, 1, b, idA, "", now)
	rb.PrevKeySig = ed25519.Sign(a, rb.payload())
	rc := newEntry(KindRotation, 1, c, idA, "", now)
	rc.PrevKeySig = ed25519.Sign(a, rc.payload())

	tr := verifyKeyring([]KeyringEntry{genesis, rb, rc}, []string{idA})
	if tr[idB].trusted || tr[idC].trusted {
		t.Fatal("a forked handover was trusted")
	}
	if !tr[idA].trusted {
		t.Fatal("the pinned root is not trusted")
	}
	// A client that pinned one successor explicitly keeps trusting it; the other stays out.
	tr = verifyKeyring([]KeyringEntry{genesis, rb, rc}, []string{idA, idB})
	if !tr[idB].trusted || tr[idC].trusted {
		t.Fatalf("explicit pin of one branch: B=%v C=%v", tr[idB].trusted, tr[idC].trusted)
	}
	// Nothing pinned is reachable: even a self-consistent chain is refused.
	tr = verifyKeyring([]KeyringEntry{genesis, rb}, []string{idC})
	if tr[idA].trusted || tr[idB].trusted {
		t.Fatal("keys not reachable from a pinned key were trusted")
	}
}

// A junk or backdated self-signed new_epoch row must not retire a real key: only
// entries a verifier trusts count as retirements (TAQ-57).
func TestUntrustedEntriesDoNotRetireKeys(t *testing.T) {
	now := time.Now().UTC()
	a, evil := key(t), key(t)
	idA := KeyID(pubOf(a))
	genesis := newEntry(KindGenesis, 1, a, "", "", now.Add(-48*time.Hour))

	// A new epoch nobody pinned, backdated before every real head.
	junk := newEntry(KindNewEpoch, 2, evil, idA, "junk", now.Add(-47*time.Hour))
	if rt := verifyKeyring([]KeyringEntry{genesis, junk}, nil)[idA].retiredAt; !rt.IsZero() {
		t.Fatalf("an unpinned new_epoch retired the real key at %v", rt)
	}
	// A rotation to a key the old key never signed for.
	forged := newEntry(KindRotation, 1, evil, idA, "", now.Add(-47*time.Hour))
	forged.PrevKeySig = ed25519.Sign(evil, forged.payload())
	if rt := verifyKeyring([]KeyringEntry{genesis, forged}, nil)[idA].retiredAt; !rt.IsZero() {
		t.Fatalf("a rotation without the old key's signature retired it at %v", rt)
	}
	// A new epoch the client did pin does retire the old key.
	idE := KeyID(pubOf(evil))
	if rt := verifyKeyring([]KeyringEntry{genesis, junk}, []string{idA, idE})[idA].retiredAt; rt.IsZero() {
		t.Fatal("a pinned new epoch did not retire the old key")
	}
}

// signedLine builds a properly signed head and the file line for it.
func signedLine(t *testing.T, k ed25519.PrivateKey, site string, seq int64, prev string) (SignedHead, []byte) {
	t.Helper()
	h := SignedHead{SiteID: site, Seq: seq, EntryHash: bytes.Repeat([]byte{byte(seq)}, 32), SignedAt: time.Unix(1_700_000_000+seq, 0).UTC(),
		Reason: ReasonHourly, KeyID: KeyID(pubOf(k))}
	h.Signature = ed25519.Sign(k, headPayloadOf(h))
	line, err := json.Marshal(fileLine{jsonHead: toJSON(h), Prev: prev})
	if err != nil {
		t.Fatal(err)
	}
	return h, line
}

const siteA = "6f1c0a52-0a8c-4a39-8f0e-0e8f2f3f0001"

func TestHighWaterHashLinkDetectsRemovedAndChangedLines(t *testing.T) {
	k := key(t)
	_, l1 := signedLine(t, k, siteA, 1, "")
	_, l2 := signedLine(t, k, siteA, 2, lineHash(l1))
	_, l3 := signedLine(t, k, siteA, 3, lineHash(l2))
	write := func(lines ...[]byte) string {
		p := filepath.Join(t.TempDir(), "hw.jsonl")
		if err := os.WriteFile(p, append(bytes.Join(lines, []byte("\n")), '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if hw, err := LoadHighWater(write(l1, l2, l3)); err != nil || len(hw.Heads()) != 3 {
		t.Fatalf("intact file: %v %v", hw, err)
	}
	if _, err := LoadHighWater(write(l1, l3)); err == nil {
		t.Fatal("a removed middle line went unnoticed")
	}
	_, l2b := signedLine(t, k, siteA, 2, "")
	if _, err := LoadHighWater(write(l1, l2b, l3)); err == nil {
		t.Fatal("a line without its link after linked lines was accepted")
	}
	if _, err := LoadHighWater(write(l2, l1)); err == nil {
		t.Fatal("reordered lines were accepted")
	}
}

// An old file written before the hash link existed still loads: unlinked lines
// are accepted as a prefix, and the next append links to the last of them.
func TestHighWaterLegacyUnlinkedPrefix(t *testing.T) {
	k := key(t)
	_, l1 := signedLine(t, k, siteA, 1, "")
	_, l2 := signedLine(t, k, siteA, 2, "")
	p := filepath.Join(t.TempDir(), "hw.jsonl")
	_ = os.WriteFile(p, append(append(l1, '\n'), append(l2, '\n')...), 0o600)
	hw, err := LoadHighWater(p)
	if err != nil || len(hw.Heads()) != 2 {
		t.Fatalf("legacy file: %v %v", hw, err)
	}
	h3, _ := signedLine(t, k, siteA, 3, "")
	if err := hw.Append(h3); err != nil {
		t.Fatal(err)
	}
	if again, err := LoadHighWater(p); err != nil || len(again.Heads()) != 3 {
		t.Fatalf("after append to a legacy file: %v %v", again, err)
	}
}

// Attacker: a writer of the volume appends a head with a very high seq. It must
// not become the signer's memory (which would refuse every real head as "lower").
func TestHighWaterIgnoresAForgedHighHead(t *testing.T) {
	real, evil := key(t), key(t)
	pubs := map[string]ed25519.PublicKey{KeyID(pubOf(real)): pubOf(real)}
	_, l1 := signedLine(t, real, siteA, 5, "")
	p := filepath.Join(t.TempDir(), "hw.jsonl")
	write := func(lines ...[]byte) {
		_ = os.WriteFile(p, append(bytes.Join(lines, []byte("\n")), '\n'), 0o600)
	}
	for name, forged := range map[string][]byte{
		"signed by a key outside the keyring": func() []byte { _, l := signedLine(t, evil, siteA, 1_000_000, lineHash(l1)); return l }(),
		"real key id, bad signature": func() []byte {
			h, _ := signedLine(t, real, siteA, 1_000_000, "")
			h.Signature = make([]byte, 64)
			l, _ := json.Marshal(fileLine{jsonHead: toJSON(h), Prev: lineHash(l1)})
			return l
		}(),
		"no link at all": func() []byte {
			h, _ := signedLine(t, real, siteA, 1_000_000, "")
			h.Signature = make([]byte, 64)
			l, _ := json.Marshal(toJSON(h))
			return l
		}(),
	} {
		write(l1, forged)
		hw, err := LoadHighWaterVerified(p, pubs)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if hs := hw.Heads(); len(hs) != 1 || hs[0].Seq != 5 {
			t.Fatalf("%s: heads = %+v, want only seq 5", name, hs)
		}
		if len(hw.Rejected()) != 1 || !strings.Contains(hw.Rejected()[0], "1000000") {
			t.Fatalf("%s: rejected = %v", name, hw.Rejected())
		}
		// The real signer keeps going and its next line links across the fake one.
		h6, _ := signedLine(t, real, siteA, 6, "")
		if err := hw.Append(h6); err != nil {
			t.Fatal(err)
		}
		again, err := LoadHighWaterVerified(p, pubs)
		if err != nil || len(again.Heads()) != 2 || again.Heads()[1].Seq != 6 {
			t.Fatalf("%s: after the next append: %+v %v", name, again, err)
		}
	}
	// Without signature checking the same file is accepted as is: the check is what rejects it.
	_, forgedOK := signedLine(t, evil, siteA, 1_000_000, lineHash(l1))
	write(l1, forgedOK)
	if hw, err := LoadHighWater(p); err != nil || len(hw.Heads()) != 2 {
		t.Fatalf("unverified load: %v %v", hw, err)
	}
}
