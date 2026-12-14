package preflight

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/hostfirewall"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"laz/internal/common/firewall"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/updates"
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

const activeHookPolicy = `UFW: active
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

func TestUFWPreflightRejectsUnsupportedHooks(t *testing.T) {
	const policy = activeHookPolicy
	const conflict = "UFW hook differs from its package version"
	report := Report{OK: true}
	checkUFW(context.Background(), &report, Installation{Firewall: &FirewallRequirements{}}, false, func(_ context.Context, script string) (string, error) {
		switch script {
		case firewall.InspectActiveUFWPolicy:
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
DEBIAN_FRONTEND=noninteractive apt-get install -y -qq python3 openssh-server >&2
ssh-keygen -A >&2
systemctl reset-failed ssh.service
systemctl start ssh.service
test ! -x /usr/sbin/ufw
echo "ufw ufw/enable boolean true" | debconf-set-selections
`
	if _, err := run(ctx, setup); err != nil {
		t.Fatal(err)
	}
	op := util.New()
	if _, err := updates.ActivateInstallationHost(ctx, op, run, nil); err != nil {
		t.Fatal(err)
	}
	var facts []provisioning.ServerFact
	draft := Report{OK: true}
	checkUFW(ctx, &draft, Installation{EnableUFW: true, Firewall: &FirewallRequirements{Listeners: []FirewallListener{{Address: ":12444", Transport: firewall.UDP, Reason: "VPN listener"}}}}, false, func(ctx context.Context, script string) (string, error) {
		if script == provisioning.ReadFirewallSSHConnection {
			return "198.51.100.7 53074 198.51.100.11 22", nil
		}
		return run(ctx, script)
	}, func(id, source string, value any, err error) {
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		facts = append(facts, provisioning.ServerFact{ID: id, Source: source, Status: provisioning.FactConfirmed, Value: raw})
	})
	if _, err := run(ctx, "test ! -x /usr/sbin/ufw"); err != nil {
		t.Fatal("preflight installed UFW", err)
	}
	accepted := provisioning.WithServerSnapshot(provisioning.WithStages(ctx, op, util.UUID{}), provisioning.ServerSnapshot{Facts: facts})
	if before, err := provisioning.ObserveUFWForApply(accepted, run); err != nil || before.Mode != firewall.UFWAbsent {
		t.Fatal("pre-package mode", before.Mode, err)
	}
	verifyRun := func(ctx context.Context, script string) (string, error) {
		if script == provisioning.ReadFirewallSSHConnection {
			return "198.51.100.7 53074 198.51.100.11 22", nil
		}
		return run(ctx, script)
	}
	for i := 0; i < 2; i++ {
		if outcome, err := updates.ActivateInstallationHost(accepted, op, verifyRun, nil); err != nil || outcome != "UFW enabled and verified" {
			t.Fatal(outcome, err)
		}
		policy, err := provisioning.ObserveUFWForApply(accepted, run)
		if err != nil || policy.Mode != firewall.UFWActive {
			t.Fatal(policy.Mode, err)
		}
	}
	if _, err := run(ctx, "! ufw status | grep -q 12444"); err != nil {
		t.Fatal("future VPN listener opened too early")
	}
	if err := provisioning.EnsureUFWListener(accepted, verifyRun, verifyRun, "masque", "198.51.100.11", util.New(), firewall.UDP, 12444); err != nil {
		t.Fatal(err)
	}
	if _, err := run(ctx, "ufw status | grep -q 12444"); err != nil {
		t.Fatal("regular installation did not open VPN listener")
	}
	if _, err := run(ctx, "ufw --force disable"); err != nil {
		t.Fatal(err)
	}
	const restrict = `set -eu
test "$(ufw status)" = 'Status: inactive'
grep -Fxq ENABLED=no /etc/ufw/ufw.conf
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
	if out, err := run(ctx, restrict); err != nil {
		t.Fatalf("deny outgoing fixture: %v\n%s", err, out)
	}
	request := Installation{Certificate: true, Firewall: &FirewallRequirements{
		Endpoints:       []hostfirewall.FirewallEndpoint{{Address: "192.0.2.11:9443", Reason: "управляющий gRPC"}},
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
	// Reuse the same persistent rules with a permissive live kernel. Opt-in
	// must evaluate the future policy and retain the actual management path.
	if _, err := run(ctx, "ufw --force disable; sha256sum /etc/default/ufw /etc/ufw/user.rules /etc/ufw/user6.rules >/root/fixture-ufw-sums"); err != nil {
		t.Fatal(err)
	}
	request.EnableUFW = true
	request.SSH.Host = "198.51.100.11"
	const installedMasque = `set -eu
systemctl stop ssh.socket ssh.service
install -d -m755 /run/sshd
systemd-run --unit=fixture-ssh --property=Type=notify /usr/sbin/sshd -D -p 2022
install -d -m 0755 /etc/masque
cat >/etc/masque/masque.toml <<'MASQUE'
[[listeners]]
listen_addr="192.0.2.14:12443"
transport="http3"
[ip_proxy]
enabled=true
tun_name="masque0"
ipv4_pool="10.89.0.0/16"
deny_targets=["::/0"]
MASQUE
chmod 0640 /etc/masque/masque.toml
install -d /etc/letsencrypt/renewal
printf '%s\n' '[renewalparams]' 'authenticator = standalone' >/etc/letsencrypt/renewal/lazgate-hysteria-fixture.conf
chmod 600 /etc/letsencrypt/renewal/lazgate-hysteria-fixture.conf
install -d /etc/hysteria /etc/lazgate-hysteria-agent
cat >/etc/hysteria/config.yaml <<'HYSTERIA'
listen: "192.0.2.15:15443"
disableUDP: true
masquerade:
  listenHTTP: "127.0.0.1:19090"
  listenHTTPS: "192.0.2.15:18443"
outbounds:
- type: direct
  direct: {mode: "4"}
- type: hysteria2
  name: lazgate-cascade
HYSTERIA
cat >/etc/hysteria/lazgate-cascade-client.yaml <<'EXIT'
server: 192.0.2.31:5443
auth: fixture-credential
EXIT
cat >/etc/lazgate-hysteria-agent/config.yaml <<'AGENT'
server_url: https://192.0.2.23:10443
agent_grpc_target: 192.0.2.23:19443
AGENT`
	if _, err := run(ctx, installedMasque); err != nil {
		t.Fatal(err)
	}
	opted := Report{OK: true}
	plan = nil
	checkUFW(ctx, &opted, request, false, func(ctx context.Context, script string) (string, error) {
		if script == provisioning.ReadFirewallSSHConnection {
			return "198.51.100.7 53074 198.51.100.11 2022", nil
		}
		return run(ctx, script)
	}, func(id, _ string, value any, err error) {
		if id == provisioning.UFWPlanFactID && err == nil {
			plan = value.([]firewall.PlanEntry)
		}
	})
	var ssh, grpc, https, masqueListener, masqueTransit, hysteriaQUIC, hysteriaHTTPS, agentHTTP, agentGRPC, cascadeExit bool
	for _, entry := range plan {
		switch {
		case entry.Direction == firewall.Incoming && entry.Port == 15443:
			hysteriaQUIC = entry.Transport == firewall.UDP && entry.Destination.String() == "192.0.2.15/32"
		case entry.Direction == firewall.Incoming && entry.Port == 18443:
			hysteriaHTTPS = entry.Transport == firewall.TCP && entry.Destination.String() == "192.0.2.15/32"
		case entry.Port == 19090:
			t.Fatal("loopback masquerade listener entered the public firewall plan")
		case entry.Direction == firewall.Outgoing && entry.Port == 5443:
			cascadeExit = entry.NeedsAllow() && entry.Transport == firewall.UDP && entry.Destination.String() == "192.0.2.31/32"
		case entry.Direction == firewall.Outgoing && entry.Port == 10443:
			agentHTTP = entry.NeedsAllow() && entry.Destination.String() == "192.0.2.23/32"
		case entry.Direction == firewall.Outgoing && entry.Port == 19443:
			agentGRPC = entry.NeedsAllow() && entry.Destination.String() == "192.0.2.23/32"
		case entry.Direction == firewall.Incoming && entry.Port == 12443:
			masqueListener = entry.NeedsAllow() && entry.Transport == firewall.UDP && entry.Destination.String() == "192.0.2.14/32"
		case entry.Direction == firewall.Routed && entry.Input == "masque0":
			masqueTransit = entry.Source.String() == "10.89.0.0/16" && entry.Output != ""
		case entry.Direction == firewall.Incoming && entry.Port == 2022:
			ssh = entry.NeedsAllow() && !entry.Source.IsValid() && !entry.Destination.IsValid()
		case entry.Direction == firewall.Outgoing && entry.Port == 9443:
			grpc = entry.NeedsAllow() && entry.Destination.String() == "192.0.2.11/32"
		case entry.Direction == firewall.Outgoing && entry.Port == 443 && !entry.Destination.IsValid():
			https = entry.Blocked()
		}
	}
	if !ssh || !grpc || !https || !masqueListener || !masqueTransit || !hysteriaQUIC || !hysteriaHTTPS || !agentHTTP || !agentGRPC || !cascadeExit || opted.OK {
		t.Fatalf("wrong activation preview: %+v", opted)
	}
	service := updates.Service{RunRemote: func(ctx context.Context, _ util.UUID, script string) (string, error) {
		if script == provisioning.ReadFirewallSSHConnection {
			return "198.51.100.7 53089 198.51.100.11 2022", nil
		}
		return run(ctx, script)
	}}
	releasePlan := updates.Plan{Inventory: updates.Inventory{UFWMode: firewall.UFWInactive}, Release: updates.Release{Version: "0.1.7"}}
	if err := service.ReviewFirewall(ctx, util.New(), &releasePlan, true); err != nil {
		t.Fatal(err)
	}
	if releasePlan.Firewall == nil || releasePlan.Firewall.RecoveryBaseline == "" || releasePlan.Firewall.Policies[firewall.Outgoing] != "DROP" {
		t.Fatal("missing host update policy")
	}
	var haveSSH, haveMasque, haveCascade, haveRenewal bool
	for _, req := range releasePlan.Firewall.Entries {
		switch req.Port {
		case 80:
			haveRenewal = req.Reason == "hysteria certificate renewal HTTP-01" && req.Direction == firewall.Incoming
		case 2022:
			haveSSH = !req.Source.IsValid() && !req.Destination.IsValid()
		case 12443:
			haveMasque = req.Destination.String() == "192.0.2.14/32"
		case 5443:
			haveCascade = req.Transport == firewall.UDP && req.Destination.String() == "192.0.2.31/32"
		}
	}
	if !haveSSH || !haveMasque || !haveCascade || !haveRenewal {
		t.Fatalf("missing reviewed update paths: %+v", releasePlan.Firewall)
	}
	if _, err := run(ctx, `set -eu
systemd-run --quiet --unit=ufw-foreign-listener python3 -m http.server 23459 --bind 0.0.0.0
for i in $(seq 1 30); do if ss -H -ltn 'sport = :23459' | grep -q .; then exit 0; fi; sleep .1; done
exit 1`); err != nil {
		t.Fatal(err)
	}
	if err := service.ReviewFirewall(ctx, util.New(), &releasePlan, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(releasePlan.Firewall.Blockers, "\n"), "23459") {
		t.Fatal("unreviewed neighbouring listener was missed", releasePlan.Firewall.Blockers)
	}
	if out, err := run(ctx, "set -eu; sha256sum -c /root/fixture-ufw-sums; ufw status | grep -Fx 'Status: inactive'"); err != nil {
		t.Fatalf("activation preview mutated host: %v %s", err, out)
	}

}

func TestUFWPreflightWithoutActivePolicy(t *testing.T) {
	for _, mode := range []string{"absent", "inactive", "unknown"} {
		t.Run(mode, func(t *testing.T) {
			report := Report{OK: true}
			var planned bool
			checkUFW(context.Background(), &report, Installation{}, false, func(_ context.Context, script string) (string, error) {
				if script != firewall.InspectActiveUFWPolicy {
					t.Fatal("unexpected UFW preparation")
				}
				return "UFW: " + mode + "\n", nil
			}, func(id, _ string, value any, err error) {
				if id == provisioning.UFWPlanFactID {
					planned = true
					if entries := value.([]firewall.PlanEntry); err != nil || len(entries) != 0 {
						t.Fatal(entries, err)
					}
				}
			})
			if len(report.Checks) != 1 || planned != report.OK || report.OK != (mode != "unknown") {
				t.Fatalf("%+v planned=%v", report, planned)
			}
		})
	}
}

func TestMissingNFTIsPlannedOnlyWithPackageCandidate(t *testing.T) {
	for _, available := range []bool{false, true} {
		r := Report{OK: true, PackagePlan: &provisioning.PackagePlan{}}
		checkUFW(context.Background(), &r, Installation{Firewall: &FirewallRequirements{}}, false, func(_ context.Context, script string) (string, error) {
			switch {
			case script == firewall.InspectActiveUFWPolicy:
				return activeHookPolicy, nil
			case script == firewall.CheckStockUFWHooks:
				return "", errors.New("Process exited with status 1: " + firewall.MissingNFTMessage)
			case strings.Contains(script, "dpkg-query"):
				return "", errors.New("missing")
			case strings.Contains(script, "apt-cache policy") && !available:
				return "", errors.New("no package")
			case strings.Contains(script, "apt-get install"):
				t.Fatal("preflight tried to install a package")
			}
			return "", nil
		}, func(string, string, any, error) {})
		status := ""
		for _, c := range r.Checks {
			if c.ID == "ufw-hooks" {
				status = c.Status
			}
		}
		if available && (status != "planned" || strings.Join(r.PackagePlan.Missing, ",") != "nftables") || !available && (status != "error" || r.OK) {
			t.Fatalf("available=%v status=%s plan=%v", available, status, r.PackagePlan)
		}
	}
}
