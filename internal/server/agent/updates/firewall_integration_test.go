package updates

import (
	"context"
	"errors"
	"fmt"
	"laz/internal/common/hostfirewall"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	awg "laz/internal/agent/amnezia/native"
	agentcmd "laz/internal/agent/common/command"
	"laz/internal/cascade"
	"laz/internal/common/firewall"
	masquecfg "laz/internal/common/protocol/masque/config"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
)

type firewallGuestRunner struct{ run provisioning.RunCommand }

func (g firewallGuestRunner) Run(ctx context.Context, argv []string, input []byte, limit int) (agentcmd.Result, error) {
	quoted := make([]string, len(argv))
	for i, arg := range argv {
		quoted[i] = util.ShellQuote(arg)
	}
	out, err := g.run(ctx, strings.Join(quoted, " "))
	code := 0
	if err != nil {
		code = 1
	}
	return agentcmd.Result{Argv: argv, Stdout: out, ExitCode: code}, err
}

type firewallHostFixture struct {
	ctx   context.Context
	guest func(string) string
	run   provisioning.RunCommand
}

func newFirewallHostFixture(t *testing.T) firewallHostFixture {
	t.Helper()
	image := os.Getenv("LAZGATE_UFW_SYSTEMD_TEST_IMAGE")
	if image == "" {
		t.Skip("requires disposable systemd image")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Minute)
	t.Cleanup(cancel)
	call := func(input, name string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Stdin = strings.NewReader(input)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v: %s", name, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	args := []string{"run", "--rm", "-d", "--privileged", "--cgroupns=private", "--tmpfs", "/run", "--tmpfs", "/run/lock", "-p", "127.0.0.1::22"}
	args = append(args, "--entrypoint", "/sbin/init", image)
	id := call("", "docker", args...)
	t.Cleanup(func() { _ = exec.Command("docker", "stop", id).Run() })
	temp := t.TempDir()
	key := filepath.Join(temp, "ssh")
	call("", "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key)
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	guest := func(script string) string { return call(script, "docker", "exec", "-i", id, "sh", "-se") }
	guest("systemctl is-system-running --wait || :\napt-get -qq update\ntest ! -x /usr/sbin/ufw\necho 'ufw ufw/enable boolean true' | debconf-set-selections\ninstall -d -m700 /root/.ssh\nprintf '%s' " + util.ShellQuote(string(pub)) + " >/root/.ssh/authorized_keys\nsystemctl start ssh")
	address := call("", "docker", "port", id, "22/tcp")
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	known := filepath.Join(temp, "known")
	hostkey := guest("cat /etc/ssh/ssh_host_ed25519_key.pub")
	if err := os.WriteFile(known, []byte("["+host+"]:"+port+" "+hostkey+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(ctx context.Context, script string) (string, error) {
		cmd := exec.CommandContext(ctx, "ssh", "-S", "none", "-F", "/dev/null", "-o", "StrictHostKeyChecking=yes", "-o", "UserKnownHostsFile="+known, "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes", "-i", key, "-p", port, "root@"+host, "sh -se")
		cmd.Stdin = strings.NewReader(script)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("SSH: %w: %s", err, out)
		}
		return strings.TrimSpace(string(out)), nil
	}
	return firewallHostFixture{ctx, guest, run}
}

func TestReleaseFirewallRecoveryDocker(t *testing.T) {
	fixture := newFirewallHostFixture(t)
	ctx, guest, run := fixture.ctx, fixture.guest, fixture.run
	service := Service{RunRemote: func(ctx context.Context, _ util.UUID, script string) (string, error) { return run(ctx, script) }}
	node := util.New()
	installation := util.New()
	installed := []Installed{{Component: Amnezia, InstallationID: installation}}
	preview := Plan{Inventory: Inventory{UFWMode: firewall.UFWAbsent}, Release: Release{Version: "0.1.7"}}
	if err := service.ReviewFirewall(ctx, node, &preview, false); err != nil || preview.Firewall != nil {
		t.Fatalf("unexpected default selection: %v", err)
	}
	if err := service.ReviewFirewall(ctx, node, &preview, true); err != nil {
		t.Fatal(err)
	}
	if preview.Firewall == nil || preview.Firewall.Policies[firewall.Incoming] != "DROP" {
		t.Fatal("missing prospective package policies")
	}
	var plannedSSH bool
	for _, entry := range preview.Firewall.Entries {
		if entry.Reason == "Management SSH" && entry.NeedsAllow() {
			plannedSSH = true
		}
	}
	if !plannedSSH {
		t.Fatalf("new package preview omitted the actual SSH flow: %+v", preview.Firewall)
	}
	guest("test ! -x /usr/sbin/ufw")
	guest(`set -eu
apt-get -qq install -y iputils-ping
ip netns add vpn-client
ip netns add vpn-exit
ip link add awg0 type veth peer name client0 netns vpn-client
ip link add vpn-wan type veth peer name exit0 netns vpn-exit
ip addr add 10.55.0.1/24 dev awg0
ip -6 addr add fd55::1/64 dev awg0 nodad
ip addr add 198.18.11.1/24 dev vpn-wan
ip -6 addr add fd77::1/64 dev vpn-wan nodad
ip link set awg0 up
ip link set vpn-wan up
ip -n vpn-client link set client0 up
ip -n vpn-client addr add 10.55.0.2/24 dev client0
ip -n vpn-client -6 addr add fd55::2/64 dev client0 nodad
ip -n vpn-client route add default via 10.55.0.1
ip -n vpn-client -6 route add default via fd55::1
ip -n vpn-exit link set exit0 up
ip -n vpn-exit addr add 198.18.11.2/24 dev exit0
ip -n vpn-exit -6 addr add fd77::2/64 dev exit0 nodad
ip -n vpn-exit route add default via 198.18.11.1
ip -n vpn-exit -6 route add default via fd77::1
sysctl -qw net.ipv4.ip_forward=1 net.ipv6.conf.all.forwarding=1
install -d -m700 /etc/lazgate-probes
cat >/etc/lazgate-probes/routes.json <<'ROUTES'
[{"input":"awg0","output":"vpn-wan","source":"10.55.0.0/24","namespace":"vpn-client","address":"10.55.0.2","target":"198.18.11.2"},
 {"input":"awg0","output":"vpn-wan","source":"fd55::/64","namespace":"vpn-client","address":"fd55::2","target":"fd77::2"}]
ROUTES
chmod 600 /etc/lazgate-probes/routes.json
`)

	vpn := awg.New(awg.Options{InterfaceName: "awg0", Runtime: agentcmd.New(agentcmd.WithRunner(firewallGuestRunner{run}))})
	rules, err := vpn.NetworkRules("10.55.0.1/24", 51820)
	if err != nil {
		t.Fatal(err)
	}
	if err = vpn.AddIPv6Network(&rules, "fd55::1/64", 51820); err != nil {
		t.Fatal(err)
	}
	if err = vpn.InstallNetworkRules(ctx, rules); err != nil {
		t.Fatal(err)
	}
	masque := masquecfg.Defaults()
	masque.IP.Enabled = true
	install, err := masquecfg.NetworkInstallScript(masque, true)
	if err != nil {
		t.Fatal(err)
	}
	guest(install)
	guest(cascade.FilterGuardScript([]cascade.LinuxSource{{Interface: "masque0"}}, true))
	guest(`set -eu
cat >/root/native-filters <<'SH'
for tool in iptables ip6tables; do
 "$tool" -S | grep -E 'lazgate-awg|LZC_GUARD|LZ_MASQUE'
 "$tool" -t nat -S | grep -E 'lazgate-awg|LZ_MASQUE'
done
SH
sh /root/native-filters >/root/native-before
for pattern in lazgate-awg LZ_MASQUE_FWD LZC_GUARD_IN; do grep -q "$pattern" /root/native-before; done`)
	guest(`install -d -m700 /etc/amnezia/amneziawg
umask 077
cat >/etc/amnezia/amneziawg/awg0.conf <<'CONF'
[Interface]
ListenPort = 51515
PreUp = ` + firewall.RequireDirectMode + `
PostUp = iptables -I INPUT -p udp --dport 51515 -m comment --comment lazgate-awg -j ACCEPT; iptables -I FORWARD -i awg0 -s 10.55.0.0/24 -m comment --comment lazgate-awg -j ACCEPT; iptables -t nat -A POSTROUTING -s 10.55.0.0/24 -o vpn-wan -m comment --comment lazgate-awg -j MASQUERADE
CONF
sha256sum /etc/amnezia/amneziawg/awg0.conf >/root/boot-before`)
	for _, scenario := range []string{"new_package", "failed_preparation", "lost_management", "failed_health", "changed_during_commit", "confirmed"} {
		tuple, err := run(ctx, provisioning.ReadFirewallSSHConnection)
		if err != nil {
			t.Fatal(err)
		}
		management, err := firewall.ManagementSSHFlow(tuple)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := run(ctx, firewall.InspectUFWPolicy)
		if err != nil {
			t.Fatal(err)
		}
		policy, err := firewall.ParseUFWPolicy(raw)
		if err != nil {
			t.Fatal(err)
		}
		initial := policy.Mode
		if scenario == "new_package" {
			if initial != firewall.UFWAbsent {
				t.Fatal("expected missing package")
			}
			policy, err = hostfirewall.InspectNewPackagePolicy(ctx, run)
			if err != nil {
				t.Fatal(err)
			}
		}
		review := &FirewallReview{Policies: policy.ConfiguredDefaults}
		if initial == firewall.UFWInactive {
			review.RecoveryBaseline, err = provisioning.InspectActivationRecovery(ctx, run)
			if err != nil {
				t.Fatal(err)
			}
		}
		review.Entries, err = firewall.PlanActivation(policy, []firewall.Requirement{
			{Flow: management, Reason: "Management SSH"},
			{Component: "amnezia", Flow: firewall.Flow{Family: firewall.IPv4, Direction: firewall.Routed, Input: "awg0", Output: "vpn-wan", Source: netip.MustParsePrefix("10.55.0.0/24")}, Reason: "Fixture VPN transit"},
			{Component: "amnezia", Flow: firewall.Flow{Family: firewall.IPv6, Direction: firewall.Routed, Input: "awg0", Output: "vpn-wan", Source: netip.MustParsePrefix("fd55::/64")}, Reason: "Fixture VPN transit"},
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range review.Entries {
			args, err := entry.AllowArguments()
			if err != nil {
				t.Fatal(err)
			}
			if len(args) != 0 {
				change := FirewallChange{Family: entry.Family, Args: args}
				if entry.Component != "" {
					change.Owner, err = ruleOwner(installed, entry.Requirement)
					if err != nil {
						t.Fatal(err)
					}
				}
				review.Changes = append(review.Changes, change)
			}
		}
		if len(review.Changes) != 3 {
			t.Fatalf("expected SSH and both transit permissions: %+v", review)
		}
		plan := Plan{ID: util.New(), Inventory: Inventory{UFWMode: initial}, Firewall: review}
		dir := "/var/lib/lazgate-provisioning/" + plan.ID.String() + "/firewall"
		if err := publishHostStep(ctx, run, dir, plan); err != nil {
			t.Fatal(err)
		}
		guest("cd " + dir + "; python3 - " + installation.String() + " <<'PY'\n" + `import sys,lifecycle as life
life.save(dict(schema=1,components={'amnezia':dict(origin='lazgate',phase='installed',versions={},installation_id=sys.argv[1])}))
life.atomic(life.OWNERS+'/lazgate-amnezia-agent',sys.argv[1].encode())
PY
`)
		guest(`install -d /etc/lazgate-amnezia-agent
printf 'node_id: ` + node.String() + `\ninstallation_id: ` + installation.String() + `\nserver_url: http://127.0.0.1:22\nagent_grpc_target: 127.0.0.1:22\n' >/etc/lazgate-amnezia-agent/config.yaml
printf '#!/bin/sh\necho 0.1.7\n' >/usr/local/bin/lazgate-amnezia-agent
chmod 0755 /usr/local/bin/lazgate-amnezia-agent
printf '[Service]\nExecStart=/usr/local/bin/lazgate-amnezia-agent\n' >/etc/systemd/system/lazgate-amnezia-agent.service
systemctl daemon-reload`)
		before, err := service.Inventory(ctx, node)
		if err != nil {
			t.Fatal(err)
		}
		if scenario == "new_package" {
			for i := 0; i < 2; i++ {
				if _, err := run(ctx, "python3 "+dir+"/worker.py ufw-package"); err != nil {
					t.Fatal(err)
				}
			}
			guest("test \"$(ufw status)\" = 'Status: inactive'; grep -Fx ENABLED=no /etc/ufw/ufw.conf; sha256sum /etc/ufw/user.rules /etc/ufw/user6.rules >/root/rules")
		}
		if scenario == "lost_management" {
			for _, action := range []string{"ufw-stage", "ufw-enable"} {
				script := "python3 " + dir + "/worker.py " + action
				if _, err := run(ctx, script); err != nil {
					t.Fatal(err)
				}
			}
			// Only the systemd timer runs inside the guest until local rollback.
			guest("for i in $(seq 1 155); do if python3 -c \"import json,sys;sys.exit(json.load(open('" + dir + "/ufw.json'))['phase']!='rolled_back')\"; then break; fi; sleep 1; done; test \"$(ufw status)\" = 'Status: inactive'; sha256sum -c /root/rules")
			script := "python3 " + dir + "/worker.py ufw-commit"
			guest("sh /root/native-filters | diff /root/native-before -; sha256sum -c /root/boot-before; test ! -e /etc/lazgate-amnezia-ufw")
			if _, err := run(ctx, script); err == nil {
				t.Fatal("late SSH confirmation succeeded")
			}
			continue
		}
		if scenario == "failed_preparation" {
			guest("install -m 0640 /dev/null /etc/lazgate-amnezia-ufw")
			for range 2 {
				err := ActivateHost(ctx, plan.ID, initial, review, run, func(context.Context) error { t.Fatal("SSH check after staging failure"); return nil })
				var restored *FirewallRestoredError
				if !errors.As(err, &restored) || !strings.Contains(err.Error(), "invalid installed VPN firewall marker") {
					t.Fatalf("missing original staging error: %v", err)
				}
			}
			guest("test \"$(ufw status)\" = 'Status: inactive'; sha256sum -c /root/rules; rm /etc/lazgate-amnezia-ufw")
			continue
		}
		if scenario == "changed_during_commit" {
			guest("cat >>" + dir + "/ufw_transaction.py <<'PY'\n" + `original_publish = publish_ownership
def publish_ownership(life,state):
    original_publish(life,state)
    with rule_file_lock(), open('/etc/default/ufw','a') as f:
        f.write('\n# administrator change during confirmation\n')
PY`)
		}
		observed := false
		err = ActivateHost(ctx, plan.ID, initial, review, run, func(ctx context.Context) error {
			observed = true
			if scenario == "failed_health" {
				_, err := run(ctx, `nft add table inet verification_test
nft 'add chain inet verification_test transit { type filter hook forward priority -10; policy accept; }'
nft add rule inet verification_test transit iifname awg0 meta nfproto ipv4 drop`)
				return err
			}
			if scenario == "new_package" {
				return provisioning.VerifyAgentEgress(ctx, run, func(_ context.Context, profile string, n, id util.UUID) error {
					if profile != "amnezia" || n != node || id != installation {
						t.Fatal("wrong agent identity")
					}
					return errors.New("no authenticated agent reply")
				})
			}
			_, err := run(ctx, "test \"$(ufw status | head -1)\" = 'Status: active'")
			return err
		})
		guest("sh /root/native-filters | diff /root/native-before -")
		if scenario == "confirmed" {
			guest(`test -s /etc/lazgate-amnezia-ufw; grep -q MASQUERADE /etc/amnezia/amneziawg/awg0.conf; ! grep -Eq 'requires a clean| -j ACCEPT' /etc/amnezia/amneziawg/awg0.conf`)
		} else {
			guest("sha256sum -c /root/boot-before; test ! -e /etc/lazgate-amnezia-ufw")
		}
		actual, inventoryErr := service.InventoryAfterActivation(ctx, node, plan.ID, before)
		if inventoryErr != nil {
			t.Fatal(inventoryErr)
		}
		if (scenario == "confirmed") != (actual.UFWMode == firewall.UFWActive) {
			t.Fatalf("unexpected final UFW mode %s", actual.UFWMode)
		}
		if !observed {
			t.Fatalf("never reached post-enable checks: %v", err)
		}
		if scenario == "failed_health" || scenario == "new_package" || scenario == "changed_during_commit" {
			if err == nil || !strings.Contains(err.Error(), "UFW changes rolled back") {
				t.Fatal(err)
			}
			guest("test \"$(ufw status)\" = 'Status: inactive'; sha256sum -c /root/rules")
			if scenario == "changed_during_commit" {
				guest("cd " + dir + "; python3 - <<'PY'\n" + `import json,lifecycle as life
state=json.load(open('ufw.json'))
assert state['reason']=='configuration_changed'
assert 'administrator change' in open('/etc/default/ufw').read()
for change in state['intent']:
    owner=change.get('owner')
    if owner:
        assert life.ufw_record(owner['installation'],str(change['family']),owner['port'],owner['transport']) is None
PY`)
			}
			if scenario == "failed_health" {
				if !strings.Contains(err.Error(), "Active VPN route exchange failed") {
					t.Fatalf("expected packet path failure: %v", err)
				}
				guest("nft delete table inet verification_test")
			}
			if scenario == "new_package" {
				if !strings.Contains(err.Error(), "agent gRPC exchange") {
					t.Fatalf("missing management path failure: %v", err)
				}
				guest("ufw allow from 192.0.2.17 to any port 18444 proto tcp; sha256sum /etc/ufw/user.rules /etc/ufw/user6.rules >/root/rules")
			}
		} else {
			if err != nil {
				t.Fatal(err)
			}
			guest("python3 -c \"import json; assert json.load(open('" + dir + "/ufw.json'))['phase']=='confirmed'\"")
			guest("cd " + dir + "; python3 - <<'PY'\n" + `import json,lifecycle as life
state=json.load(open('ufw.json'))
with life.locked():
    life.provisioning_cleanup_units(ignored_owner="lazgate-amnezia-agent")
    for change in state['intent']:
        owner=change.get('owner')
        if not owner: continue
        family=str(change['family'])
        item=life.ufw_record(owner['installation'],family,owner['port'],owner['transport'])
        assert item['marker']==change['marker'] and item['phase']=='confirmed'
        life.ufw_remove_listener(owner['component'],owner['installation'],family,port=owner['port'],transport=owner['transport'])
        assert life.ufw_record(owner['installation'],family,owner['port'],owner['transport']) is None
PY
ufw status | grep -q '18444'
! ufw status | grep -q 'awg0'
`)
			if _, err := run(ctx, "true"); err != nil {
				t.Fatalf("removing VPN-owned rules broke management SSH: %v", err)
			}

		}
	}
}

func TestReviewActiveUFWCapturesOriginalPortWithoutActivation(t *testing.T) {
	service := Service{RunRemote: func(_ context.Context, _ util.UUID, script string) (string, error) {
		if script == firewall.InspectPublicIPv6 {
			return "GLOBAL6: no", nil
		}
		if strings.Contains(script, "config.yaml") {
			return "listen: '0.0.0.0:7443'", nil
		}
		t.Fatalf("unexpected probe %q", script)
		return "", nil
	}}
	plan := Plan{Inventory: Inventory{UFWMode: firewall.UFWActive}, Components: []PlannedComponent{{Installed: Installed{Component: Hysteria}}}}
	node := util.New()
	for range 2 {
		if err := service.ReviewFirewall(t.Context(), node, &plan, false); err != nil {
			t.Fatal(err)
		}
		if plan.Firewall != nil || len(plan.NetworkPaths) != 1 {
			t.Fatalf("activation or baseline: %+v", plan)
		}
		entry := plan.NetworkPaths[0]
		if entry.Component != "hysteria" || entry.Port != 7443 || entry.Transport != firewall.UDP {
			t.Fatal(entry)
		}
	}
}
