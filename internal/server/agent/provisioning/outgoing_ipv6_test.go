package provisioning

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestOutgoingIPv6Detection(t *testing.T) {
	for _, tc := range []struct {
		name              string
		mode              OutgoingIPv6Mode
		inventory, result string
		enabled, fail     bool
		calls             int
	}{
		{name: "forced off", mode: IPv6Off},
		{name: "forced on", mode: IPv6On, enabled: true},
		{name: "invalid", mode: "invalid", fail: true},
		{name: "no IPv6", inventory: `[]`, calls: 1},
		{name: "ULA only", inventory: `[{"addr_info":[{"local":"fd00::1"}]}]`, calls: 1},
		{name: "tentative", inventory: `[{"addr_info":[{"local":"2606:4700::1","tentative":true}]}]`, calls: 1},
		{name: "malformed", inventory: `not json`, calls: 1, fail: true},
		{name: "unreachable", inventory: `[{"addr_info":[{"local":"2606:4700::1"}]}]`, result: "IPV6_UNAVAILABLE", calls: 2},
		{name: "reachable", inventory: `[{"addr_info":[{"local":"2606:4700::1"}]}]`, result: "IPV6_OK", calls: 2, enabled: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			got, err := DetectOutgoingIPv6(context.Background(), tc.mode, func(_ context.Context, script string) (string, error) {
				calls++
				if calls == 1 {
					return tc.inventory, nil
				}
				for _, required := range []string{"--ipv6", "--noproxy '*'", "--max-time 8", "ip -6 route get", "one.one.one.one", "dns.google"} {
					if !strings.Contains(script, required) {
						t.Errorf("missing %s", required)
					}
				}
				return tc.result, nil
			})
			if got != tc.enabled || (err != nil) != tc.fail || calls != tc.calls {
				t.Fatalf("enabled=%v err=%v calls=%d", got, err, calls)
			}
		})
	}
	failure := errors.New("SSH failed")
	if _, err := DetectOutgoingIPv6(context.Background(), IPv6Auto, func(context.Context, string) (string, error) { return "", failure }); !errors.Is(err, failure) {
		t.Fatal(err)
	}
}
