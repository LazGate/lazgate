package domainname

import (
	"strings"
	"testing"
)

func TestDomain(t *testing.T) {
	for input, want := range map[string]string{"Пример.РФ.": "xn--e1afmkfd.xn--p1ai", "XN--E1AFMKFD.XN--P1AI": "xn--e1afmkfd.xn--p1ai", "bücher.example": "xn--bcher-kva.example", "bu\u0308cher.example": "xn--bcher-kva.example", "faß.de": "xn--fa-hia.de", "example。com": "example.com", "localhost": "localhost", "ru": "ru"} {
		got, err := Domain(input)
		if err != nil || got != want {
			t.Errorf("%q: %q %v; want %q", input, got, err, want)
		}
		again, err := Domain(got)
		if err != nil || again != got {
			t.Errorf("not idempotent: %q", input)
		}
	}
	for _, input := range []string{"", "*", "*.example.com", "a*b.example", "a..b", "-a.com", "a-.com", "https://example.com", "user@example.com", "example.com:443", "a/b.com", "a_b.com", "127.0.0.1", "１２７.０.０.１", "999.1.1.1", "0x7f000001", "0x7f.0.0.1", "::1", "xn--.com", "a\x00.com", strings.Repeat("a", 64) + ".com", strings.Repeat("a.", 127) + "com"} {
		if got, err := Domain(input); err == nil {
			t.Errorf("accepted %q as %q", input, got)
		}
	}
}
func TestSuffixAndHost(t *testing.T) {
	if got, err := Suffix("*.РФ."); err != nil || got != "xn--p1ai" {
		t.Fatal(got, err)
	}
	for in, want := range map[string]string{"[2001:db8::1]": "2001:db8::1", "127.0.0.1": "127.0.0.1", "Пример.РФ": "xn--e1afmkfd.xn--p1ai"} {
		if got, err := Host(in); err != nil || got != want {
			t.Fatal(in, got, err)
		}
	}
	for _, in := range []string{"[127.0.0.1]", "[example.com]", "fe80::1%eth0", "example.com:443", "*.example.com"} {
		if _, err := Host(in); err == nil {
			t.Fatal("accepted", in)
		}
	}
	if got, err := Label("123"); err != nil || got != "123" {
		t.Fatal(got, err)
	}
	if _, err := Label("a.b"); err == nil {
		t.Fatal("accepted multiple labels")
	}
}

func TestAddressAndURL(t *testing.T) {
	if got, err := Address("пример.рф:443"); err != nil || got != "xn--e1afmkfd.xn--p1ai:443" {
		t.Fatal(got, err)
	}
	if got, err := Address(":80"); err != nil || got != ":80" {
		t.Fatal(got, err)
	}
	got, err := HTTPURL("https://user:fixture@пример.рф:8443/path?q=1#fragment")
	if err != nil || got != "https://user:fixture@xn--e1afmkfd.xn--p1ai:8443/path?q=1#fragment" {
		t.Fatal(got, err)
	}
	if got, err := HTTPURL("https://[2001:db8::1]/"); err != nil || got != "https://[2001:db8::1]/" {
		t.Fatal(got, err)
	}
}
