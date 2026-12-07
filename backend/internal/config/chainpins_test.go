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
	c.loadChain()
	if !slices.Equal(c.ChainKeyPins, []string{a, b}) || len(c.BadChainKeyPins()) != 0 {
		t.Fatalf("pins = %v, bad %v", c.ChainKeyPins, c.BadChainKeyPins())
	}
	t.Setenv("CHAIN_KEY_PINS", " , ")
	c = Config{}
	if c.loadChain(); len(c.ChainKeyPins) != 0 {
		t.Fatalf("only commas: %v", c.ChainKeyPins)
	}
}

// The API and the worker (SOS delivery) share Load: a typo in the pin must not
// stop either. The bad value is kept, so the record check matches no key.
func TestBadChainKeyPinDoesNotStopTheStart(t *testing.T) {
	for k, v := range map[string]string{
		"DATABASE_URL": "postgres://x", "KEYCLOAK_URL": "http://kc", "KEYCLOAK_REALMS": "r", "SETTINGS_ENCRYPTION_KEY": "k",
		"CHAIN_KEY_PINS": "not-a-fingerprint," + strings.Repeat("a", 63),
	} {
		t.Setenv(k, v)
	}
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(c.ChainKeyPins) != 2 || len(c.BadChainKeyPins()) != 2 {
		t.Fatalf("pins = %v, bad %v", c.ChainKeyPins, c.BadChainKeyPins())
	}
}
