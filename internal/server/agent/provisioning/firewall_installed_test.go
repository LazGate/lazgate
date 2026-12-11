package provisioning

import (
	"context"
	"fmt"
	"laz/internal/common/hostfirewall"
	"strings"
	"testing"
)

func TestInstalledAWGFirewallIncludesCascadeTransit(t *testing.T) {
	run := func(_ context.Context, script string) (string, error) {
		switch {
		case strings.Contains(script, "awg show awg0 listen-port"):
			return "5443\n" + `[{"ifname":"awg0","addr_info":[{"scope":"global","local":"10.8.1.1","prefixlen":24},{"scope":"global","local":"fd03::1","prefixlen":64},{"scope":"link","local":"fe80::1","prefixlen":64}]}]`, nil
		case strings.Contains(script, "cascade-routing.json"):
			return `{"version":1,"source":{"interface":"awg0"},"outgoing_ipv6":false}`, nil
		case strings.Contains(script, "route show table main default"):
			return `[{"dev":"ens3"}]`, nil
		}
		return "", fmt.Errorf("unexpected probe")
	}
	flows, err := hostfirewall.InstalledAWGFirewall(context.Background(), run, true)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		"IPv4 incoming udp/5443": true, "IPv6 incoming udp/5443": true,
		"IPv4 routed in awg0 out ens3 from 10.8.1.0/24":       true,
		"IPv4 routed in awg0 out lz-awg-out from 10.8.1.0/24": true,
		"IPv6 routed in awg0 out ens3 from fd03::/64":         true,
	}
	for _, req := range flows {
		if !want[req.Flow.String()] {
			t.Fatalf("unexpected %s", req.Flow)
		}
		delete(want, req.Flow.String())
	}
	if len(want) != 0 {
		t.Fatal(want)
	}
}

func TestInstalledAWGFirewallRejectsInvalidPool(t *testing.T) {
	flows, err := hostfirewall.InstalledAWGFirewall(context.Background(), func(context.Context, string) (string, error) {
		return "5443\n" + `[{"ifname":"awg0","addr_info":[{"scope":"global","local":"10.8.1.1","prefixlen":0}]}]`, nil
	}, false)
	if err == nil || len(flows) != 0 {
		t.Fatalf("accepted invalid pool: %v %v", flows, err)
	}
}
