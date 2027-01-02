package config

import (
	"bytes"
	"laz/internal/common/protocol/cascade"
	"laz/internal/common/util"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRender(t *testing.T) {
	i := Integration{"/run/lazgate-shoes-agent/auth.sock", "/run/shoes/management.sock"}
	s := Defaults()
	for _, mode := range []string{"off", "auto", "caddy", "http3"} {
		if mode != "off" {
			s.Web = &Web{Mode: "auto", Content: "hello", Status: 200}
			s.Salamander = "test-secret"
		}
		if mode == "caddy" {
			s.LocalHTTP = "127.0.0.1:8137"
		} else {
			s.LocalHTTP = ""
		}
		if mode == "http3" {
			s.Web.Mode = "http3"
		}
		data, e := s.Render("example.org", i)
		if e != nil {
			t.Fatal(e)
		}
		b, e := s.Render("example.org", i)
		if e != nil || !bytes.Equal(data, b) {
			t.Fatal("unstable rendering")
		}
		if bin := os.Getenv("SHOES_TEST_BINARY"); bin != "" {
			file := filepath.Join(t.TempDir(), "service.yaml")
			if err := os.WriteFile(file, data, 0600); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command(bin, "--dry-run", file).CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
		}
	}
}
func TestRenderedCascade(t *testing.T) {
	s := Defaults()
	s.Salamander = "incoming-only"
	s.DNS = []Upstream{{URL: "udp://1.1.1.1"}, {URL: "https://1.1.1.1/dns-query", ServerName: "cloudflare-dns.com", Strategy: "ipv4_only"}}
	s.ACLYAML = "- masks: ['blocked.example']\n  action: block"
	s.Tunnel = &Tunnel{Host: "exit.example.org", Port: 443, ID: util.New(), Password: "test", UDP: true, Policy: cascade.Policy{Default: cascade.Tunnel, Rules: []cascade.Rule{{Kind: cascade.Domain, Values: []string{"example.org", "example.net"}, Action: cascade.Direct}, {Kind: cascade.Network, Values: []string{"192.0.2.0/24"}, Action: cascade.Tunnel}}}}
	s.Client = map[string]int{"datagram_tx_queue": 262144, "quic_send_window": 1048576}
	raw, err := s.Render("example.org", Integration{"/run/auth.sock", "/run/management.sock"})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(raw, []byte("client_group:")) != 1 || bytes.Count(raw, []byte("incoming-only")) != 1 || bytes.Index(raw, []byte("blocked.example")) < bytes.Index(raw, []byte("127.0.0.0/8")) {
		t.Fatal("incorrect routing order or duplicate client")
	}
	if bin := os.Getenv("SHOES_TEST_BINARY"); bin != "" {
		file := filepath.Join(t.TempDir(), "cascade.yaml")
		if err = os.WriteFile(file, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(bin, "--dry-run", file).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
}
func TestRejectUnsafeFragments(t *testing.T) {
	for _, raw := range []string{"- global_settings: {}", "- masks: {path: /tmp/x}", "- masks: [{any: [{url: 'https://x'}]}]", "- masks: &a [x]\n  client_chain: *a", "- masks: [x]\n---\n- address: '0.0.0.0:53'", "- masks: {any_destination: true}\n  override_address: 'localhost:22'", "- masks: 'rules.srs'"} {
		s := Defaults()
		s.ACLYAML = raw
		if s.Validate() == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}
func TestReleaseYAML(t *testing.T) {
	s := Defaults()
	s.IPv4Only = true
	s.BindIPv4Only = true
	s.Global = map[string]int{"hy2_quic_idle_seconds": 63}
	s.LogLevel = "warn"
	raw, err := s.Render("example.org", Integration{"/run/auth.sock", "/run/management.sock"})
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"0.0.0.0:443", "::/0", "hy2_quic_idle_seconds: 63", "log_level: warn"} {
		if !bytes.Contains(raw, []byte(value)) {
			t.Fatal(value)
		}
	}
	if bin := os.Getenv("SHOES_TEST_BINARY"); bin != "" {
		file := filepath.Join(t.TempDir(), "service.yaml")
		if err = os.WriteFile(file, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if out, e := exec.Command(bin, "--dry-run", file).CombinedOutput(); e != nil {
			t.Fatalf("%v %s", e, out)
		}
	}
	s.BlockedCountries = []string{"FI"}
	if !s.RequiresGeo() || s.PinGeo("../file") == nil {
		t.Fatal("GeoIP selection")
	}
	h := string(bytes.Repeat([]byte("abcd"), 16))
	if err = s.PinGeo(h); err != nil {
		t.Fatal(err)
	}
	b, e := s.Render("example.org", Integration{"/run/auth.sock", "/run/management.sock"})
	if e != nil || !bytes.Contains(b, []byte("/etc/shoes/geoip-"+h+".dat")) {
		t.Fatal(e)
	}
}

func TestWebAndHTTP01ListenFamilies(t *testing.T) {
	for _, tc := range []struct {
		name               string
		v4                 bool
		mode, http, local  string
		contains, excludes []string
	}{
		{"dual", false, "auto", "", "", []string{"[::]:80", "[::]:443", "force_https: true", "listen_https:"}, []string{"0.0.0.0:80"}},
		{"ipv4", true, "auto", "", "", []string{"0.0.0.0:80", "mode: auto"}, []string{"[::]"}},
		{"caddy", false, "auto", "", "127.0.0.1:8137", []string{"127.0.0.1:8137", "listen_http:"}, []string{"[::]:80", "listen_https:", "force_https:"}},
		{"explicit IPv4", false, "manual", "0.0.0.0:80", "", []string{"0.0.0.0:80", "listen_http:"}, []string{"[::]:80"}},
		{"http3", false, "http3", "", "", []string{"[::]:80", "mode: http3"}, []string{"listen_http:", "listen_https:"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := Defaults()
			s.BindIPv4Only = tc.v4
			s.Web = &Web{Mode: tc.mode, HTTP: tc.http, Status: 200, Content: "hello"}
			s.LocalHTTP = tc.local
			raw, err := s.Render("example.org", Integration{"/run/lazgate-shoes-agent/auth.sock", "/run/shoes/management.sock"})
			if err != nil {
				t.Fatal(err)
			}
			for _, v := range tc.contains {
				if !bytes.Contains(raw, []byte(v)) {
					t.Errorf("missing %q", v)
				}
			}
			for _, v := range tc.excludes {
				if bytes.Contains(raw, []byte(v)) {
					t.Errorf("unexpected %q", v)
				}
			}
		})
	}
}

func TestGeneratedCIDRPreservesAddressFamily(t *testing.T) {
	s := Defaults()
	s.IPv4Only = true
	s.Tunnel = &Tunnel{Host: "exit.example.org", Port: 443, ID: util.New(), Password: "test", Policy: cascade.Policy{Default: cascade.Direct, Rules: []cascade.Rule{
		{Kind: cascade.Network, Values: []string{"0.0.0.0/0", "192.0.2.2", "2001:db8::1"}, Action: cascade.Tunnel},
	}}}
	_, rules, err := s.routing()
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 4 {
		t.Fatalf("unexpected rules count %d", len(rules))
	}
	for i, expected := range map[int][]string{1: {"::/0"}, 2: {"0.0.0.0/0", "192.0.2.2/32", "2001:db8::1/128"}} {
		conditions, _ := rules[i]["conditions"].(fields)
		cidrs, _ := conditions["ip_cidr"].([]string)
		if !slices.Equal(cidrs, expected) || rules[i]["masks"] != nil {
			t.Errorf("rule %d lost IP family: %v", i, rules[i])
		}
	}
	s.Tunnel.Policy.Rules[0].Values = []string{"::ffff:192.0.2.2/128"}
	if _, _, err = s.routing(); err == nil {
		t.Fatal("mapped address unexpectedly accepted")
	}
}

func TestNativeResolverCacheAndFamilyGuard(t *testing.T) {
	for _, only := range []bool{false, true} {
		s := Defaults()
		s.IPv4Only = only
		render := func() string {
			t.Helper()
			data, err := s.Render("example.org", Integration{"/run/auth.sock", "/run/management.sock"})
			if err != nil {
				t.Fatal(err)
			}
			return string(data)
		}
		if raw := render(); strings.Contains(raw, "default_dns:") || strings.Contains(raw, "- ::/0") != only {
			t.Fatalf("implicit resolver or IPv6 guard changed, IPv4 only=%v", only)
		}
		ttl := uint32(42)
		s.DNS = []Upstream{{URL: "system", Cache: &ttl}, {URL: "udp://192.0.2.1", Strategy: "ipv4_then_ipv6"}}
		raw := render()
		if !strings.Contains(raw, "native_cache_secs: 42") || strings.Count(raw, "ip_strategy:") != 1 || strings.Contains(raw, "ip_strategy: ipv4_only") != only || s.DNS[1].Strategy != "ipv4_then_ipv6" {
			t.Fatalf("explicit resolver or strategy changed, IPv4 only=%v", only)
		}
	}
}

func TestDNSApplicableOptions(t *testing.T) {
	n := uint32(3)
	for _, u := range []Upstream{
		{URL: "system", Strategy: "ipv4_only"}, {URL: "system", Attempts: &n},
		{URL: "tls://192.0.2.1/ignored"}, {URL: "https://dns.example/query?ignored=true"},
		{URL: "udp://192.0.2.1:"}, {URL: "tcp://192.0.2.1", Cache: &n},
		{URL: "https://dns.example/dns-query", Bootstrap: "udp://bootstrap.example"},
	} {
		if u.valid() {
			t.Errorf("accepted ignored or invalid option in %s", u.URL)
		}
	}
	for _, u := range []Upstream{
		{URL: "system", Cache: &n, Timeout: &n},
		{URL: "tls://dns.example", Bootstrap: "system"},
		{URL: "https://dns.example/dns-query"},
		{URL: "https://dns.example/dns-query", Bootstrap: "udp://192.0.2.1"},
	} {
		if !u.valid() {
			t.Fatalf("rejected %s", u.URL)
		}
		if bin := os.Getenv("SHOES_TEST_BINARY"); bin != "" {
			settings := Defaults()
			settings.DNS = []Upstream{u}
			data, err := settings.Render("example.org", Integration{"/run/auth.sock", "/run/management.sock"})
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(t.TempDir(), "resolver.yaml")
			if err := os.WriteFile(file, data, 0600); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command(bin, "--dry-run", file).CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
		}
	}
}

func TestManagedWebListenerCollisions(t *testing.T) {
	for _, test := range []struct{ http, https, local string }{
		{"127.0.0.1:80", "", ""},
		{"", "[::]:80", ""},
		{"0.0.0.0:80", "", "127.0.0.1:28267"},
		{"[::]:28267", "", "127.0.0.1:28267"},
		{"", "0.0.0.0:28267", "127.0.0.1:28267"},
		{"0.0.0.0:8443", "127.0.0.1:8443", ""},
		{"[::]:8443", "[::1]:8443", ""},
	} {
		s := Defaults()
		s.Web = &Web{Mode: "manual", HTTP: test.http, HTTPS: test.https, Status: 200}
		s.LocalHTTP = test.local
		if s.Validate() == nil {
			t.Errorf("accepted overlapping binds %+v", test)
		}
	}
	s := Defaults()
	s.Web = &Web{Mode: "manual", HTTP: "192.0.2.41:80", HTTPS: "192.0.2.42:443", Status: 200}
	raw, err := s.Render("example.org", Integration{"/run/auth.sock", "/run/management.sock"})
	if err != nil || bytes.Count(raw, []byte("192.0.2.41:80")) != 2 || bytes.Contains(raw, []byte("[::]:80")) {
		t.Fatal("manual HTTP and challenge must share a listener", err)
	}
}
