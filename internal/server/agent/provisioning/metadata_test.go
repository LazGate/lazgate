package provisioning

import (
	"slices"
	"testing"
)

func TestNormalizeServerIP(t *testing.T) {
	for input, want := range map[string]string{
		" 104.128.142.63 ":      "104.128.142.63",
		"2001:0db8:0:0:0:0:0:1": "2001:db8::1",
		"::ffff:104.128.142.63": "104.128.142.63",
	} {
		got, err := NormalizeServerIP(input)
		if err != nil || got != want {
			t.Fatalf("NormalizeServerIP(%q) = %q, %v", input, got, err)
		}
	}
	for _, input := range []string{"", "server.example", "https://1.1.1.1", "1.1.1.1:22", "127.1", "010.0.0.1", "[::1]", "fe80::1%eth0"} {
		if _, err := NormalizeServerIP(input); err == nil {
			t.Fatalf("invalid IP accepted: %q", input)
		}
	}
}

func TestCountryMetadata(t *testing.T) {
	for input, want := range map[string]string{"fi": "FI", " NL ": "NL", "aq": "AQ", "": ""} {
		got, err := NormalizeServerRegion(input)
		if err != nil || got != want {
			t.Fatalf("NormalizeServerRegion(%q) = %q, %v", input, got, err)
		}
	}
	for _, value := range []string{"auto", "Finland", "FI-Helsinki", "ZZ", "001", "SU", "DD", "BU", "TP", "ZR", "UK", "XK"} {
		if _, err := NormalizeServerRegion(value); err == nil {
			t.Fatalf("invalid region accepted: %q", value)
		}
	}
	codes := SupportedCountries()
	if len(codes) != 249 || len(slices.Compact(slices.Clone(codes))) != len(codes) {
		t.Fatal("expected 249 unique country and territory codes")
	}
	for _, code := range []string{"RU", "DE", "MM", "TL", "CD", "GB", "AQ", "AX"} {
		if !slices.Contains(codes, code) {
			t.Fatalf("country catalog is missing %s", code)
		}
	}
}
