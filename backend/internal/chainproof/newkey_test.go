package chainproof

import (
	"crypto/ed25519"
	"crypto/rand"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/securepatrol/backend/internal/signer"
)

// forgedEpoch is a self-signed new_epoch row anyone who can write the keyring can make.
func forgedEpoch(t *testing.T, prev string) Key {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id, at := signer.KeyID(pub), t0.Add(-time.Minute)
	sig := ed25519.Sign(key, signer.KeyPayload(signer.KindNewEpoch, 2, id, pub, prev, at))
	return Key{KeyID: id, Epoch: 2, Kind: signer.KindNewEpoch, PublicKey: hexs(pub), PrevKeyID: prev, CreatedAt: at.Format(time.RFC3339Nano), NewKeySig: hexs(sig)}
}

// An unpinned new key is reported and changes nothing else (TAQ-62).
func TestForgedNewEpochOnlyWarns(t *testing.T) {
	for name, edit := range map[string]func(*fixture){
		"valid":  func(*fixture) {},
		"broken": func(f *fixture) { f.b.Entries[2].Record = `{"n": 99}` },
	} {
		f := newFixture(t, 8, 4, 8)
		edit(f)
		before := f.verify(Options{})
		if before.KeyWarnings != nil || before.UnpinnedKeys != nil || Summarize(before, true).Warning != "" {
			t.Fatalf("%s: warning without a new key: %v", name, before.KeyWarnings)
		}
		row := forgedEpoch(t, f.pin)
		f.b.Keyring = append(f.b.Keyring, row)
		after := f.verify(Options{})
		if len(after.KeyWarnings) != 1 || !strings.Contains(after.KeyWarnings[0], "untrusted new_epoch present") || !reflect.DeepEqual(after.UnpinnedKeys, []string{row.KeyID}) {
			t.Fatalf("%s: warnings %v, keys %v", name, after.KeyWarnings, after.UnpinnedKeys)
		}
		sum, was := Summarize(after, true), Summarize(before, true)
		if sum.Warning != WarningUnpinnedNewKey || !strings.Contains(sum.WarningMessage, row.KeyID) || !strings.Contains(sum.WarningMessage, "out of band") || !strings.Contains(sum.WarningMessage, "beside any pin you already have") {
			t.Fatalf("%s: summary %+v", name, sum)
		}
		sum.Warning, sum.WarningMessage = "", ""
		after.KeyWarnings, after.UnpinnedKeys = nil, nil
		if sum != was || !reflect.DeepEqual(after, before) || after.Code() != before.Code() {
			t.Fatalf("%s: the forged row changed the verdict:\n%+v\n%+v", name, before, after)
		}
		if r := f.verify(Options{Pins: []string{f.pin, row.KeyID}}); r.KeyWarnings != nil {
			t.Fatalf("%s: a pinned key still warns: %v", name, r.KeyWarnings)
		}
	}
}

// The keyring of a bundle is untrusted text: it must not be able to print lines of its own.
func TestNewKeyWarningCannotForgeOutputLines(t *testing.T) {
	f := newFixture(t, 4, 4)
	row := forgedEpoch(t, f.pin)
	row.KeyID, row.PrevKeyID, row.Reason = "x\nRESULT: VALID", "\x1b[2Jy", "z\nRESULT: VALID"
	f.b.Keyring = append(f.b.Keyring, row)
	r := f.verify(Options{})
	if len(r.KeyWarnings) != 1 {
		t.Fatalf("warnings %v", r.KeyWarnings)
	}
	if s := r.KeyWarnings[0] + Summarize(r, true).WarningMessage; strings.ContainsAny(s, "\n\x1b") {
		t.Fatalf("raw control characters: %q", s)
	}
}
