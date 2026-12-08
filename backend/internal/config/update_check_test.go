package config

import "testing"

func TestUpdateCheckURL(t *testing.T) {
	for in, want := range map[string]string{
		"": DefaultUpdateCheckURL, "off": "", " off ": "", "https://mirror.example/tags": "https://mirror.example/tags",
	} {
		if got := updateCheckURL(in); got != want {
			t.Errorf("updateCheckURL(%q) = %q, want %q", in, got, want)
		}
	}
}
