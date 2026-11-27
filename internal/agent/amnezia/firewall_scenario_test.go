package amnezia

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"laz/internal/agent/amnezia/native"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func firewallFixture(t *testing.T) (*localVPN, *[]string, *bool, *native.FirewallExecutor) {
	t.Helper()
	calls := []string{}
	offline := false
	var run native.FirewallExecutor = func(_ context.Context, args []string, input []byte) error {
		calls = append(calls, strings.Join(args, " ")+"\n"+string(input))
		return nil
	}
	httpClient := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if offline {
			return nil, errors.New("offline")
		}
		body := "203.0.113.0/24\n"
		if strings.Contains(r.URL.Path, "ipv6") {
			body = "2001:db8::/32\n"
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})}
	m := newTestVPN(native.Options{FirewallStatePath: filepath.Join(t.TempDir(), "geo.json"), FirewallExecutor: func(ctx context.Context, args []string, input []byte) error { return run(ctx, args, input) }, GeoHTTP: httpClient})
	return m, &calls, &offline, &run
}

func TestApplyRefreshRollbackAndRestore(t *testing.T) {
	m, calls, offline, _ := firewallFixture(t)
	ctx := context.Background()
	if err := m.applyFirewall(ctx, []string{"nl", "NL"}, false, false); err != nil {
		t.Fatal(err)
	}
	saved, _ := os.ReadFile(m.FirewallPath())
	text := strings.Join(*calls, "\n")
	for _, want := range []string{"ipset restore", "ipset swap", "iptables -w 5 -I FORWARD -i awg0", "ip6tables -w 5 -I INPUT -i awg0", " dst ", "203.0.113.0/24", "2001:db8::/32"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q", want)
		}
	}
	if strings.Contains(text, "--dport") {
		t.Fatal("GeoIP must not change VPN listen port")
	}
	*offline = true
	*calls = nil
	if err := m.applyFirewall(ctx, []string{"DE"}, false, false); err == nil {
		t.Fatal("download failure accepted")
	}
	if len(*calls) != 0 {
		t.Fatal("failed download touched firewall")
	}
	after, _ := os.ReadFile(m.FirewallPath())
	if string(saved) != string(after) {
		t.Fatal("failed update changed cache")
	}
	if err := m.RestoreFirewall(ctx); err != nil {
		t.Fatal("offline restore:", err)
	}
	if err := m.applyFirewall(ctx, nil, false, false); err != nil {
		t.Fatal(err)
	}
	state, _ := m.ReadFirewall()
	if len(state.IPv4)+len(state.IPv6) != 0 {
		t.Fatal("disable left blocked networks")
	}
	if err := m.applyFirewall(ctx, []string{"NL"}, false, false); err != nil {
		t.Fatal("rollback must use cached country:", err)
	}
	state, _ = m.ReadFirewall()
	state.UpdatedAt = time.Now().Add(-25 * time.Hour)
	raw, _ := json.Marshal(state)
	if err := os.WriteFile(m.FirewallPath(), raw, 0600); err != nil {
		t.Fatal(err)
	}
	*calls = nil
	if err := m.refreshFirewall(ctx); err == nil {
		t.Fatal("refresh failure not reported")
	}
	if len(*calls) != 0 {
		t.Fatal("refresh failure touched active sets")
	}
}

func TestKernelFailureRollsBackWithoutCommitting(t *testing.T) {
	m, calls, _, executor := firewallFixture(t)
	ctx := context.Background()
	if err := m.applyFirewall(ctx, []string{"NL"}, false, false); err != nil {
		t.Fatal(err)
	}
	saved, _ := os.ReadFile(m.FirewallPath())
	run := func(_ context.Context, args []string, input []byte) error {
		*calls = append(*calls, strings.Join(args, " ")+"\n"+string(input))
		return nil
	}
	failed := false
	*executor = func(ctx context.Context, args []string, input []byte) error {
		if len(args) > 1 && args[1] == "swap" && !failed {
			failed = true
			return errors.New("kernel failure")
		}
		return run(ctx, args, input)
	}
	*calls = nil
	if err := m.applyFirewall(ctx, nil, false, false); err == nil {
		t.Fatal("kernel failure accepted")
	}
	after, _ := os.ReadFile(m.FirewallPath())
	if string(saved) != string(after) {
		t.Fatal("failed swap committed")
	}
	if !strings.Contains(strings.Join(*calls, "\n"), "203.0.113.0/24") {
		t.Fatal("previous sets were not restored")
	}
}

func TestRejectMalformedListsAndCountries(t *testing.T) {
	for _, raw := range []string{"", "<html>error</html>", "0.0.0.0/0", "2001:db8::/32", "1.2.3.0/24\nflush active"} {
		if _, err := native.ParseCountryList(raw, false); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	m, calls, _, _ := firewallFixture(t)
	if err := m.applyFirewall(context.Background(), []string{"NL;reboot"}, false, false); err == nil {
		t.Fatal("invalid country accepted")
	}
	if len(*calls) > 0 {
		t.Fatal("invalid country touched runtime")
	}
}

func TestBootRefusesMissingSnapshot(t *testing.T) {
	m, calls, _, _ := firewallFixture(t)
	if err := m.RestoreFirewall(context.Background()); err == nil {
		t.Fatal("missing boot snapshot accepted")
	}
	if len(*calls) != 0 {
		t.Fatal("missing snapshot touched firewall")
	}
}

func TestInternalProtectionWorksOfflineAndCanBeDisabled(t *testing.T) {
	m, calls, offline, _ := firewallFixture(t)
	*offline = true
	ctx := context.Background()
	if err := m.applyFirewall(ctx, nil, true, false); err != nil {
		t.Fatal(err)
	}
	state, err := m.ReadFirewall()
	if err != nil || !state.ProtectInternal {
		t.Fatalf("protection not persisted: %v", err)
	}
	text := strings.Join(*calls, "\n")
	for _, network := range []string{"10.0.0.0/8", "169.254.0.0/16", "100.64.0.0/10", "fc00::/7", "fe80::/10", "::1/128"} {
		if !strings.Contains(text, network) {
			t.Fatalf("missing %s", network)
		}
	}
	if err := m.RestoreFirewall(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.applyFirewall(ctx, nil, false, false); err != nil {
		t.Fatal(err)
	}
	state, err = m.ReadFirewall()
	if err != nil || state.ProtectInternal {
		t.Fatalf("protection not disabled: %v", err)
	}
}

func TestFirewallRollbackSurvivesRequestCancellation(t *testing.T) {
	m, _, _, executor := firewallFixture(t)
	if err := m.applyFirewall(context.Background(), []string{"NL"}, false, false); err != nil {
		t.Fatal(err)
	}
	previous, err := os.ReadFile(m.FirewallPath())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	failed, restored := false, false
	*executor = func(commandCtx context.Context, args []string, input []byte) error {
		if !failed && len(args) > 1 && args[1] == "swap" {
			failed = true
			cancel()
			return ctx.Err()
		}
		if failed {
			if commandCtx.Err() != nil {
				t.Fatal("rollback received canceled context")
			}
			restored = restored || strings.Contains(string(input), "203.0.113.0/24")
		}
		return nil
	}
	if err := m.applyFirewall(ctx, nil, false, false); !errors.Is(err, context.Canceled) {
		t.Fatalf("lost original failure: %v", err)
	}
	after, err := os.ReadFile(m.FirewallPath())
	if err != nil {
		t.Fatal(err)
	}
	if !restored || string(previous) != string(after) {
		t.Fatal("cancellation changed committed firewall state")
	}
}
