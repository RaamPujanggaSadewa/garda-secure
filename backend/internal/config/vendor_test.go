package config

import "testing"

func TestCheckVendorRealm(t *testing.T) {
	realms := []string{"vendor", "client1"}
	cases := []struct {
		name     string
		vendor   string
		platform []string
		ok       bool
	}{
		{"unset leaves everything as before", "", nil, true},
		{"unset with any platform realms", "", []string{"client1"}, true},
		{"listed and the only platform realm", "vendor", []string{"vendor"}, true},
		{"a typo", "vendr", []string{"vendr"}, false},
		{"platform realms empty means any realm", "vendor", nil, false},
		{"another platform realm", "vendor", []string{"client1"}, false},
		{"a second platform realm", "vendor", []string{"vendor", "client1"}, false},
	}
	for _, c := range cases {
		cfg := &Config{KeycloakRealms: realms, VendorRealm: c.vendor, PlatformAdminRealms: c.platform}
		if err := cfg.CheckVendorRealm(); (err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok = %v", c.name, err, c.ok)
		}
	}
}
