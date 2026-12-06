package preflight

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"laz/internal/common/firewall"
	"laz/internal/server/agent/provisioning"
)

func TestFirewallRequirementsRespectBindingAndOutgoingIPv6(t *testing.T) {
	requirements := FirewallRequirements{
		Listeners: []FirewallListener{
			{Transport: firewall.UDP, Address: ":443", Reason: "QUIC"},
			{Transport: firewall.TCP, Address: "127.0.0.1:8080", Reason: "local statistics"},
			{Transport: firewall.TCP, Address: "192.0.2.1:8443", Reason: "HTTPS"},
		},
		ProxyTransports: []firewall.Transport{firewall.TCP, firewall.UDP},
	}
	flows, err := requirements.flows(true, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(flows) != 5 {
		t.Fatalf("unexpected flows %+v", flows)
	}
	if flows[1].Family != firewall.IPv6 || flows[2].Destination != netip.MustParsePrefix("192.0.2.1/32") ||
		flows[3].Family != firewall.IPv4 || flows[4].Family != firewall.IPv4 {
		t.Fatalf("listener and outbound family constraints were lost: %+v", flows)
	}
}

func TestUFWPreflightRejectsUnsupportedHooks(t *testing.T) {
	const policy = `UFW: inactive
GLOBAL6: no
IPV6: no
OUTPUT: ACCEPT
--- config
0000000000000000000000000000000000000000000000000000000000000000  /etc/default/ufw
0000000000000000000000000000000000000000000000000000000000000000  /etc/ufw/ufw.conf
0000000000000000000000000000000000000000000000000000000000000000  /etc/ufw/before.rules
0000000000000000000000000000000000000000000000000000000000000000  /etc/ufw/after.rules
--- live4
-P INPUT ACCEPT
-P FORWARD ACCEPT
-P OUTPUT ACCEPT
--- saved4
*filter
COMMIT
--- end
`
	const conflict = "UFW hook differs from its package version"
	report := Report{OK: true}
	checkUFW(context.Background(), &report, Installation{Firewall: &FirewallRequirements{}}, false, func(_ context.Context, script string) (string, error) {
		switch script {
		case firewall.InspectUFWPolicy:
			return policy, nil
		case firewall.CheckStockUFWHooks:
			return "", errors.New(conflict)
		}
		return "", nil
	}, func(string, string, any, error) {})
	for _, check := range report.Checks {
		if check.ID == "ufw-hooks" && check.Status == "error" && check.Detail == conflict && !report.OK {
			return
		}
	}
	t.Fatalf("unsupported hooks did not block preflight: %+v", report)
}

func TestRestrictedUFWInstallationEgressDocker(t *testing.T) {
	image := os.Getenv("LAZGATE_UFW_SYSTEMD_TEST_IMAGE")
	if image == "" {
		t.Skip("set the disposable Ubuntu systemd fixture image")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "docker", "run", "--rm", "-d", "--privileged", "--cgroupns=private",
		"--tmpfs", "/run", "--tmpfs", "/run/lock", "--entrypoint", "/sbin/init", image).Output()
	if err != nil {
		t.Fatal(err)
	}
	id := strings.TrimSpace(string(raw))
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = exec.CommandContext(cleanup, "docker", "stop", id).Run()
	})
	run := func(ctx context.Context, script string) (string, error) {
		cmd := exec.CommandContext(ctx, "docker", "exec", "-i", id, "/bin/sh", "-s")
		cmd.Stdin = strings.NewReader(script)
		out, err := cmd.Output()
		if failure, ok := err.(*exec.ExitError); ok {
			return string(out), errors.New(strings.TrimSpace(string(failure.Stderr)))
		}
		return string(out), err
	}
	const setup = `set -eu
for i in $(seq 1 50); do
    test ! -S /run/systemd/private || break
    sleep .1
done
state=$(systemctl is-system-running --wait || :)
case "$state" in running|degraded) ;; *) exit 1 ;; esac
apt-get update -qq >&2
DEBIAN_FRONTEND=noninteractive apt-get install -y -qq ufw nftables iproute2 >&2
install -d /etc/letsencrypt
printf '%s\n' 'server = https://192.0.2.10/directory' >/etc/letsencrypt/cli.ini
printf '%s\n' 'nameserver 192.0.2.53' >/etc/resolv.conf
ufw default deny outgoing
ufw allow out proto tcp to 192.0.2.10 port 443
ufw allow out proto udp to 192.0.2.53 port 53
ufw allow out proto tcp to 192.0.2.53 port 53
ufw --force enable
sha256sum /etc/default/ufw /etc/ufw/user.rules /etc/ufw/user6.rules >/root/fixture-ufw-sums
`
	if out, err := run(ctx, setup); err != nil {
		t.Fatalf("deny outgoing fixture: %v\n%s", err, out)
	}
	request := Installation{Certificate: true, Firewall: &FirewallRequirements{
		Endpoints:       []provisioning.FirewallEndpoint{{Address: "192.0.2.11:9443", Reason: "управляющий gRPC"}},
		DownloadURLs:    []string{"https://192.0.2.12/fixture"},
		ProxyTransports: []firewall.Transport{firewall.TCP, firewall.UDP},
	}}
	report := Report{OK: true}
	var plan []firewall.PlanEntry
	checkUFW(ctx, &report, request, false, run, func(id, _ string, value any, err error) {
		if id == "ufw_plan" && err == nil {
			plan = value.([]firewall.PlanEntry)
		}
	})
	expected := map[string]bool{"192.0.2.10/32": false, "192.0.2.53/32": false, "192.0.2.11/32": true, "192.0.2.12/32": true}
	for _, entry := range plan {
		address := entry.Destination.String()
		if blocked, found := expected[address]; found {
			if entry.Blocked() != blocked {
				t.Fatalf("incorrect deny-outgoing disposition: %+v", entry)
			}
			delete(expected, address)
		}
	}
	if len(expected) != 0 || report.OK {
		t.Fatalf("incomplete read-only UFW report: missing=%v checks=%+v", expected, report.Checks)
	}
	if out, err := run(ctx, "set -eu; sha256sum -c /root/fixture-ufw-sums; iptables -S OUTPUT | grep -Fx -- '-P OUTPUT DROP'"); err != nil {
		t.Fatalf("preflight changed the firewall policy: %v\n%s", err, out)
	}
}
