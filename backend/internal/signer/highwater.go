package signer

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
)

// HighWater is the signer's own record of what it has signed: an append-only
// file on the signer's volume, outside the database. The database owner can
// delete signed_heads; it cannot make the signer forget what is in this file.
// Each head is appended and fsynced BEFORE it is stored in signed_heads, and
// the signer refuses to go below or contradict anything in it. The file also
// feeds the export for offline anchoring (TAQ-22).
type HighWater struct {
	path  string
	mu    sync.Mutex
	heads []SignedHead

	loaded   bool        // the file was read (an unread HighWater is only a path)
	lastHash string      // hash of the last accepted line (the next line links to it)
	torn     bool        // the file ends in a half-written line
	tornAt   int64       // where that line starts
	rejected []Rejection // lines set aside by LoadHighWaterVerified
}

// jsonHead is the line format of the file and of the export.
type jsonHead struct {
	SiteID    string `json:"site_id"`
	Seq       int64  `json:"seq"`
	EntryHash string `json:"entry_hash"`
	SignedAt  string `json:"signed_at"`
	Reason    string `json:"reason"`
	KeyID     string `json:"key_id"`
	Signature string `json:"signature"`
}

func toJSON(h SignedHead) jsonHead {
	return jsonHead{h.SiteID, h.Seq, hex.EncodeToString(h.EntryHash), h.SignedAt.UTC().Format(time.RFC3339Nano),
		h.Reason, h.KeyID, hex.EncodeToString(h.Signature)}
}

func fromJSON(j jsonHead) (SignedHead, error) {
	hash, err1 := hex.DecodeString(j.EntryHash)
	sig, err2 := hex.DecodeString(j.Signature)
	at, err3 := time.Parse(time.RFC3339Nano, j.SignedAt)
	if err1 != nil || err2 != nil || err3 != nil {
		return SignedHead{}, fmt.Errorf("malformed head record for seq %d", j.Seq)
	}
	return SignedHead{SiteID: j.SiteID, Seq: j.Seq, EntryHash: hash, SignedAt: at, Reason: j.Reason, KeyID: j.KeyID, Signature: sig}, nil
}

// Rejection is a line of the file that is not a head this signer wrote.
type Rejection struct {
	Line       int
	SiteID     string
	Seq        int64
	KeyID      string
	UnknownKey bool // the key is not in the keyring (as opposed to a bad signature)
	Reason     string
}

func (r Rejection) String() string {
	return fmt.Sprintf("line %d (site %s, seq %d): %s", r.Line, r.SiteID, r.Seq, r.Reason)
}

// fileLine is one line of the file: the head plus the hash link (hex sha256 of
// the previous accepted line's bytes, without its newline; empty on the first).
type fileLine struct {
	jsonHead
	Prev string `json:"prev,omitempty"`
}

func lineHash(line []byte) string {
	sum := sha256.Sum256(line)
	return hex.EncodeToString(sum[:])
}

// LoadHighWater reads the file without checking signatures: it checks the hash
// link and nothing else. It never writes: a torn last line is left in place and
// ignored in memory (Append then refuses until RepairTornTail runs, which only
// the signer's startup path does). A missing file is an empty record.
func LoadHighWater(path string) (*HighWater, error) { return loadHighWater(path, nil) }

// LoadHighWaterVerified is LoadHighWater that also checks every head's
// signature against pubs (key id -> public key). A line whose signature does
// not verify, or whose key is unknown, is not a head this signer wrote: it is
// set aside (Rejected) and neither counts as memory nor blocks signing, so a
// writer of the volume cannot inject a high fake head to stop the signer.
func LoadHighWaterVerified(path string, pubs map[string]ed25519.PublicKey) (*HighWater, error) {
	if pubs == nil {
		pubs = map[string]ed25519.PublicKey{}
	}
	return loadHighWater(path, pubs)
}

func loadHighWater(path string, pubs map[string]ed25519.PublicKey) (*HighWater, error) {
	hw := &HighWater{path: path, loaded: true}
	raw, err := os.ReadFile(path) // #nosec G304 -- path is operator-supplied config
	if os.IsNotExist(err) {
		return hw, nil
	}
	if err != nil {
		return nil, fmt.Errorf("high-water file: %w", err)
	}
	// A crash in the middle of an append leaves a last line without its newline.
	// That head was never stored (the insert comes after the sync) and nothing
	// was signed from it, so it is ignored; any other damage is an error.
	if len(raw) > 0 && raw[len(raw)-1] != '\n' {
		hw.torn = true
		hw.tornAt = int64(bytes.LastIndexByte(raw, '\n') + 1)
		raw = raw[:hw.tornAt]
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for n := 1; sc.Scan(); n++ {
		line := sc.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var fl fileLine
		if err := json.Unmarshal(line, &fl); err != nil {
			return nil, fmt.Errorf("high-water file line %d: %w", n, err)
		}
		h, err := fromJSON(fl.jsonHead)
		if err != nil {
			return nil, fmt.Errorf("high-water file line %d: %w", n, err)
		}
		if pubs != nil {
			pub, ok := pubs[h.KeyID]
			switch {
			case !ok:
				hw.rejected = append(hw.rejected, Rejection{Line: n, SiteID: h.SiteID, Seq: h.Seq, KeyID: h.KeyID, UnknownKey: true,
					Reason: "key " + h.KeyID + " is not in the keyring"})
				continue
			case !verify(pub, headPayloadOf(h), h.Signature):
				hw.rejected = append(hw.rejected, Rejection{Line: n, SiteID: h.SiteID, Seq: h.Seq, KeyID: h.KeyID, Reason: "signature does not verify"})
				continue
			}
		}
		// Every accepted line after the first carries the link; the first carries none.
		// There is no "unlinked prefix": that would let a writer strip every link and
		// then delete lines unnoticed.
		switch {
		case fl.Prev != hw.lastHash && fl.Prev != "":
			return nil, fmt.Errorf("high-water file line %d: hash link broken (a line was removed, changed or reordered)", n)
		case fl.Prev == "" && hw.lastHash != "":
			return nil, fmt.Errorf("high-water file line %d: hash link missing (links stripped?)", n)
		}
		hw.lastHash = lineHash(line)
		hw.heads = append(hw.heads, h)
	}
	return hw, sc.Err()
}

func headPayloadOf(h SignedHead) []byte {
	return HeadPayload(h.SiteID, h.Seq, h.EntryHash, h.SignedAt, h.KeyID)
}

// Rejected lists lines that were set aside because their signature did not
// verify or their key is unknown. They stay in the file; an operator should look at them.
func (hw *HighWater) Rejected() []string {
	out := make([]string, len(hw.rejected))
	for i, r := range hw.rejected {
		out[i] = r.String()
	}
	return out
}

// RejectedDetail is Rejected with the fields.
func (hw *HighWater) RejectedDetail() []Rejection { return append([]Rejection(nil), hw.rejected...) }

// TornTail reports whether the file ends in a half-written line.
func (hw *HighWater) TornTail() bool { return hw.torn }

// RepairTornTail cuts a half-written last line off the file. Only the signer's
// startup path calls it; verify, export and restore-heads must leave the file alone.
func (hw *HighWater) RepairTornTail() error {
	hw.mu.Lock()
	defer hw.mu.Unlock()
	if !hw.torn {
		return nil
	}
	if err := os.Truncate(hw.path, hw.tornAt); err != nil {
		return fmt.Errorf("high-water file: %w", err)
	}
	hw.torn = false
	return nil
}

// Heads returns every head in the file, oldest first.
func (hw *HighWater) Heads() []SignedHead {
	hw.mu.Lock()
	defer hw.mu.Unlock()
	return append([]SignedHead(nil), hw.heads...)
}

// ForSite returns the heads of one site, oldest first.
func (hw *HighWater) ForSite(site string) []SignedHead {
	var out []SignedHead
	for _, h := range hw.Heads() {
		if h.SiteID == site {
			out = append(out, h)
		}
	}
	return out
}

// Append writes a head to the file and syncs it to disk before returning.
func (hw *HighWater) Append(h SignedHead) error {
	hw.mu.Lock()
	defer hw.mu.Unlock()
	if hw.torn {
		return errors.New("high-water file ends in a half-written line: restart the signer to repair it")
	}
	line, err := json.Marshal(fileLine{jsonHead: toJSON(h), Prev: hw.lastHash})
	if err != nil {
		return err
	}
	f, err := os.OpenFile(hw.path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600) // #nosec G304 -- path is operator-supplied config
	if err != nil {
		return fmt.Errorf("high-water file: %w", err)
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		_ = f.Close()
		return fmt.Errorf("high-water file: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("high-water file sync: %w", err)
	}
	if err := f.Close(); err != nil {
		return err
	}
	hw.heads = append(hw.heads, h)
	hw.lastHash = lineHash(line)
	return nil
}
