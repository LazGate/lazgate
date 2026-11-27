package preflight

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/server/agent/provisioning"
	"net/netip"
	"strconv"
	"strings"
	"testing"
)

func TestInstallationRecommendationsValidateWholeCandidate(t *testing.T) {
	p := Installation{IPv6: provisioning.IPv6Off, Ports: []Port{{"udp", 443, "endpoint_port"}, {"tcp", 1024, "http_port"}}, Subnet: "10.8.1.0/24", Validate: func() error { return nil }}
	p.ValidatePort = func(_ int, port int) error {
		if port < 1027 {
			return errors.New("other listener constraint")
		}
		return nil
	}
	p.ValidateSubnet = func(prefix netip.Prefix) error {
		if prefix == netip.MustParsePrefix("10.0.1.0/24") {
			return errors.New("another configuration constraint")
		}
		return nil
	}
	run := func(_ context.Context, script string) (string, error) {
		switch script {
		case "ss -H -ltnp":
			return "LISTEN 0 128 [::]:1024 [::]:* users:((\"web\",pid=1,fd=3))", nil
		case "ss -H -lunp":
			return "UNCONN 0 0 *:443 *:* users:((\"vpn\",pid=2,fd=4))\nUNCONN 0 0 *:1027 *:*", nil
		case "ip -j -4 route show table all":
			return `[{"dst":"default"},{"dst":"10.8.0.0/16"},{"dst":"10.0.0.0/24"}]`, nil
		default:
			t.Fatalf("unexpected command %q", script)
			return "", nil
		}
	}
	r := CheckInstallation(context.Background(), p, run)
	if r.OK {
		t.Fatal("conflicts accepted")
	}
	for _, c := range r.Checks {
		if strings.HasPrefix(c.ID, "port:") {
			port, e := strconv.Atoi(c.Values["suggested"])
			if e != nil || p.ValidatePort(0, port) != nil || port == 1024 || c.ID == "port:0" && port == 1027 {
				t.Fatalf("unsafe port: %+v", c)
			}
		}
		if c.ID == "subnet" {
			if c.Values["subnet"] != "10.0.2.0/24" {
				t.Fatalf("unsafe subnet %+v", c)
			}
		}
	}
	p.Validate = func() error { return errors.New("another invalid setting") }
	r = CheckInstallation(context.Background(), p, run)
	for _, c := range r.Checks {
		if c.Values["suggested"] != "" || c.Values["subnet"] != "" {
			t.Fatalf("recommended invalid candidate %+v", c)
		}
	}
}

func TestInstallationDoesNotGuessFromMissingInventory(t *testing.T) {
	p := Installation{IPv6: provisioning.IPv6Off, Ports: []Port{{"tcp", 443, "port"}}, Subnet: "10.8.1.0/24", SSH: provisioning.SSHConfig{Password: "secret-value"}}
	r := CheckInstallation(context.Background(), p, func(context.Context, string) (string, error) { return "", errors.New("denied secret-value") })
	if r.OK {
		t.Fatal("missing inventory accepted")
	}
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), "secret-value") {
		t.Fatal("secret exposed")
	}
	for _, c := range r.Checks {
		if c.Values["suggested"] != "" {
			t.Fatal("guessed port")
		}
	}
}

func TestSubnetSuggestionPreservesPrefixAndRejectsAllConflicts(t *testing.T) {
	for _, bits := range []int{16, 24, 30} {
		p, ok := SuggestSubnet(bits, []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12")}, func(netip.Prefix) error { return nil })
		if !ok || p.Bits() != bits || !netip.MustParsePrefix("192.168.0.0/16").Contains(p.Addr()) {
			t.Fatal(p, ok)
		}
	}
	if _, ok := SuggestSubnet(24, nil, func(netip.Prefix) error { return errors.New("invalid full candidate") }); ok {
		t.Fatal("invalid suggestion")
	}
}

func TestExistingListenerAllowedButDuplicateNotAllowed(t *testing.T) {
	p := Installation{Ports: []Port{{"tcp", 443, "one"}, {"tcp", 443, "two"}}, AllowedPorts: map[string]map[int]bool{"tcp": {443: true}}}
	r := Report{OK: true}
	checkPorts(context.Background(), &r, p, func(context.Context, string) (string, error) { return "", nil }, true)
	if r.OK {
		t.Fatal("duplicate listener allowed")
	}
}
