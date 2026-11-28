package amneziaconfig

import "testing"

func TestDNSAddressFamilies(t *testing.T) {
	for _, v := range []string{"10.0.0.53", "2606:4700:4700::1111", "1.1.1.1, fd00::53"} {
		if _, err := ValidateDNS(v); err != nil {
			t.Fatal(v, err)
		}
	}
	for _, v := range []string{"", "dns.example", "[::1]:53", "1.2.3.999", "::1\nPrivateKey = injected"} {
		if _, err := ValidateDNS(v); err == nil {
			t.Fatal("invalid DNS accepted", v)
		}
	}
}
