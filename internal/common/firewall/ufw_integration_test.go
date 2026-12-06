package firewall

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"laz/internal/common/util"
)

func TestUFWPolicyDocker(t *testing.T) {
	if os.Getenv("LAZGATE_UFW_DOCKER_TEST") != "1" {
		t.Skip("set LAZGATE_UFW_DOCKER_TEST=1 to run with a disposable Docker network namespace")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	const setup = `set -eu
apt-get update -qq >&2
DEBIAN_FRONTEND=noninteractive apt-get install -y -qq ufw iproute2 >/tmp/install.log 2>&1 || { tail -n 40 /tmp/install.log >&2; exit 1; }
ufw allow from 192.0.2.0/29 to any port 2222 proto tcp >&2
ufw deny from 198.51.100.0/24 to any port 443 proto udp >&2
ufw allow 443/udp >&2
ufw reject from 203.0.113.0/24 to any port 9443 proto tcp >&2
ufw allow 9443/tcp >&2
ufw allow 10443/tcp comment 'owned by outside operator' >&2
ufw --force enable >&2
ufw version >&2
iptables --version >&2
ufw reload >&2
sha256sum /etc/ufw/user.rules /etc/ufw/user6.rules >/tmp/before-saved
iptables -S >/tmp/before-live4
ip6tables -S >/tmp/before-live6
(
`
	const verify = `)
printf '%s\n' '--- fingerprint'
(
`
	var dryRuns strings.Builder
	for _, family := range []Family{IPv4, IPv6} {
		args, err := AllowArguments(Flow{Family: family, Direction: Incoming, Transport: UDP, Port: 8443})
		if err != nil {
			t.Fatal(err)
		}
		expectedChain, excludedChain := "ufw-user-input", "ufw6-user-input"
		if family == IPv6 {
			expectedChain, excludedChain = excludedChain, expectedChain
		}
		fmt.Fprintf(&dryRuns, "preview=$(ufw --dry-run %s)\n", strings.Join(args, " "))
		fmt.Fprintf(&dryRuns, "printf '%%s\\n' \"$preview\" | grep -q -- '-A %s .*--dport 8443'\n", expectedChain)
		fmt.Fprintf(&dryRuns, "if printf '%%s\\n' \"$preview\" | grep -q -- '-A %s .*--dport 8443'; then exit 1; fi\n", excludedChain)
	}
	flow := Flow{Family: IPv4, Direction: Incoming, Transport: UDP, Port: 8443}
	marker := util.New()
	script := func(marker util.UUID, remove bool, expectedError string) string {
		return fixtureUFWChange(t, flow, marker, remove, expectedError)
	}
	exerciseApply := script(marker, false, "") + script(marker, false, "") + `
iptables -C ufw-user-input -p udp --dport 8443 -j ACCEPT
if ip6tables -C ufw6-user-input -p udp --dport 8443 -j ACCEPT 2>/dev/null; then exit 1; fi
ufw reload >&2
iptables -C ufw-user-input -p udp --dport 8443 -j ACCEPT
` + script(util.New(), true, "external or uncertain ownership") + script(marker, true, "") + script(marker, true, "") + `
if iptables -C ufw-user-input -p udp --dport 8443 -j ACCEPT 2>/dev/null; then exit 1; fi
`
	exerciseForeignRule := `ufw deny 8443/udp >&2
sha256sum /etc/ufw/user.rules /etc/ufw/user6.rules >/tmp/before-foreign
` + script(marker, false, "external or uncertain ownership") + `
sha256sum -c /tmp/before-foreign >&2
iptables -C ufw-user-input -p udp --dport 8443 -j DROP
ufw delete deny 8443/udp >&2
`
	exerciseExternalFileEdit := `printf '%s\n' 'checking manual UFW file edit' >&2
cp /etc/ufw/user.rules /tmp/original-user.rules
sed -i '/### END RULES ###/i -A ufw-user-input -p tcp --dport 9459 -j DROP' /etc/ufw/user.rules
sha256sum /etc/ufw/user.rules >/tmp/manual-ufw-edit
` + script(marker, false, "rewrite unrelated persistent firewall configuration") + `
sha256sum -c /tmp/manual-ufw-edit >&2
cp /tmp/original-user.rules /etc/ufw/user.rules
`
	route := Flow{Family: IPv6, Direction: Routed, Input: "masque0", Output: "lz-awg-out", Source: netip.MustParsePrefix("2001:db8:18::/64")}
	exerciseRoute := "echo 'checking IPv6 routed rule' >&2\n" + fixtureUFWChange(t, route, marker, false, "") + `ip6tables -C ufw6-user-forward -i masque0 -o lz-awg-out -s 2001:db8:18::/64 -j ACCEPT
` + fixtureUFWChange(t, route, marker, true, "")
	exerciseDisabledCleanup := script(marker, false, "") + "ufw disable >&2\n" +
		script(marker, true, "") + `ufw --force enable >&2
if iptables -C ufw-user-input -p udp --dport 8443 -j ACCEPT 2>/dev/null; then exit 1; fi
`
	exerciseDormant := "ufw disable >&2\n" + script(marker, false, "") + script(marker, false, "") + `
ufw status | grep -qx 'Status: inactive'
grep -q -- '--dport 8443' /etc/ufw/user.rules
ufw --force enable >&2
iptables -C ufw-user-input -p udp --dport 8443 -j ACCEPT
` + script(marker, true, "")
	exercisePendingAppend := script(marker, false, "") + `
iptables -D ufw-user-input -p udp --dport 8443 -j ACCEPT
` + script(marker, false, "") + `
iptables -C ufw-user-input -p udp --dport 8443 -j ACCEPT
` + script(marker, true, "")
	const finish = `sha256sum -c /tmp/before-saved >&2
iptables -S | cmp - /tmp/before-live4
ip6tables -S | cmp - /tmp/before-live6
`
	// A pending edit to a persistent hook must invalidate a plan before
	// reload even while the live rules and CLI-owned files are identical.
	checkPersistentDrift := `printf '%s\n' '# fixture external hook change' >>/etc/ufw/before.rules
printf '%s\n' '--- changed-fingerprint'
(`
	outputPolicy := `ufw allow out to 198.51.100.10 port 443 proto tcp >&2
ufw default deny outgoing >&2
iptables -S OUTPUT | grep -qx -- '-P OUTPUT DROP'
printf '%s\n' '--- restricted-output'
(` + "\n" + InspectUFWPolicy + "\n)\n"
	disableIPv6 := `ufw disable >&2
sed -i 's/^IPV6=yes$/IPV6=no/' /etc/default/ufw
ufw --force enable >&2
printf '%s\n' '--- ipv6-disabled'
(` + "\n" + InspectUFWPolicy + "\n)\n"
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "-i", "--cap-add=NET_ADMIN", "debian:bookworm-slim", "sh", "-s")
	cmd.Stdin = strings.NewReader(setup + InspectUFWPolicy + verify + InspectUFWFingerprint + ")\n" + dryRuns.String() + finish + exerciseApply + finish + exerciseForeignRule + finish + exerciseExternalFileEdit + finish + exerciseRoute + finish + exerciseDisabledCleanup + finish + exerciseDormant + finish + exercisePendingAppend + finish + checkPersistentDrift + "\n" + InspectUFWFingerprint + ")\n" + outputPolicy + disableIPv6)
	out, err := cmd.Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			t.Fatalf("disposable UFW container: %v\n%s", err, exit.Stderr)
		}
		t.Fatal(err)
	}
	base, extras, ok := strings.Cut(string(out), "--- restricted-output\n")
	if !ok {
		t.Fatal("missing UFW output policy")
	}
	output, disabledIPv6, ok := strings.Cut(extras, "--- ipv6-disabled\n")
	if !ok {
		t.Fatal("missing IPv6-disabled UFW policy")
	}
	raw, digest, ok := strings.Cut(base, "--- fingerprint\n")
	if !ok {
		t.Fatal("missing UFW fingerprint")
	}
	policy, err := ParseUFWPolicy(raw)
	if err != nil {
		t.Fatal(err)
	}
	unchanged, changed, ok := strings.Cut(digest, "--- changed-fingerprint\n")
	if !ok || !strings.HasPrefix(unchanged, fmt.Sprintf("%x ", policy.Fingerprint)) {
		t.Fatal("fingerprint changed across identical inspections")
	}
	if strings.TrimSpace(unchanged) == strings.TrimSpace(changed) {
		t.Fatal("external persistent hook change did not invalidate the fingerprint")
	}
	plan, err := PlanUFW(policy, []Requirement{
		{Flow: Flow{Family: IPv4, Direction: Incoming, Transport: UDP, Port: 443}, Reason: "QUIC"},
		{Flow: Flow{Family: IPv6, Direction: Incoming, Transport: UDP, Port: 443}, Reason: "QUIC"},
		{Flow: Flow{Family: IPv4, Direction: Incoming, Transport: TCP, Port: 2222}, Reason: "test restricted SSH rule"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !plan[0].Blocked() || plan[1].Disposition != alreadyAllowed || plan[2].Disposition != conflictingRule {
		t.Fatalf("unexpected plan %+v", plan)
	}
	foreign, err := PlanUFW(policy, []Requirement{
		{Flow: Flow{Family: IPv4, Direction: Incoming, Transport: TCP, Port: 9443}, Reason: "reject preceding allow"},
		{Flow: Flow{Family: IPv4, Direction: Incoming, Transport: TCP, Port: 10443}, Reason: "reused external rule"},
	})
	if err != nil || len(foreign) != 2 || !foreign[0].Blocked() || foreign[1].Disposition != alreadyAllowed {
		t.Fatalf("unexpected external rule plan %+v: %v", foreign, err)
	}
	restricted, err := ParseUFWPolicy(output)
	if err != nil {
		t.Fatal(err)
	}
	allowed := Flow{Family: IPv4, Direction: Outgoing, Transport: TCP, Port: 443, Destination: netip.MustParsePrefix("198.51.100.10/32")}
	blocked := allowed
	blocked.Destination = netip.MustParsePrefix("198.51.100.11/32")
	egress, err := PlanUFW(restricted, []Requirement{{Flow: allowed, Reason: "pinned endpoint"}, {Flow: blocked, Reason: "new endpoint"}})
	if err != nil || len(egress) != 2 || !restricted.RestrictedOutput() || egress[0].Blocked() || !egress[1].Blocked() {
		t.Fatalf("unexpected deny-outgoing plan %+v: %v", egress, err)
	}
	withoutIPv6, err := ParseUFWPolicy(disabledIPv6)
	if err != nil {
		t.Fatal(err)
	}
	v6, err := PlanUFW(withoutIPv6, []Requirement{{Flow: route, Reason: "IPv6 VPN transit"}})
	if err != nil || len(v6) != 1 || v6[0].Disposition != unavailableIP {
		t.Fatalf("unexpected IPv6-disabled plan %+v: %v", v6, err)
	}
}

func fixtureUFWChange(t *testing.T, flow Flow, marker util.UUID, remove bool, expectedError string) string {
	t.Helper()
	var placeholder [32]byte
	placeholder[0] = 1
	body, err := UFWRuleChangeScript(flow, placeholder, marker, remove)
	if err != nil {
		t.Fatal(err)
	}
	path := "/etc/ufw/user.rules"
	if flow.Family == IPv6 {
		path = "/etc/ufw/user6.rules"
	}
	preamble := "fixture_digest=$(sha256sum " + path + ")\n" + `fixture_digest=${fixture_digest%% *}
`
	wrapped := strings.Replace(body, fmt.Sprintf("%x", placeholder), `"$fixture_digest"`, 1)
	if expectedError != "" {
		return preamble + "if (\n" + wrapped + ") >/tmp/expected-ufw-error 2>&1; then cat /tmp/expected-ufw-error >&2; exit 1; fi\ngrep -Fq '" + expectedError + "' /tmp/expected-ufw-error || { cat /tmp/expected-ufw-error >&2; exit 1; }\n"
	}
	return preamble + "(\n" + wrapped + ") >&2\n"
}
