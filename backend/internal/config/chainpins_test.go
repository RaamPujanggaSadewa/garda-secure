package config

import (
	"slices"
	"strings"
	"testing"
)

func TestChainKeyPins(t *testing.T) {
	a, b := strings.Repeat("a1", 32), strings.Repeat("b2", 32)
	t.Setenv("CHAIN_KEY_PINS", " "+strings.ToUpper(a)+" , "+b)
	var c Config
	if err := c.loadChain(); err != nil || !slices.Equal(c.ChainKeyPins, []string{a, b}) {
		t.Fatalf("pins = %v, %v", c.ChainKeyPins, err)
	}
	t.Setenv("CHAIN_KEY_PINS", "")
	if c = (Config{}); c.loadChain() != nil || len(c.ChainKeyPins) != 0 {
		t.Fatalf("empty: %v", c.ChainKeyPins)
	}
	// A typo must stop the start: silently unpinned or unmatched would both mislead.
	for _, bad := range []string{a[:63], a + "0", "not-a-fingerprint"} {
		t.Setenv("CHAIN_KEY_PINS", bad)
		if err := (&Config{}).loadChain(); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
}
