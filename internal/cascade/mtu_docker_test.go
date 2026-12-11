package cascade

import (
	"context"
	_ "embed"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

//go:embed testdata/mtu-network.sh
var mtuNetworkFixture string

//go:embed testdata/mtu-traffic.sh
var mtuTrafficFixture string

func TestCascadeMSSAndPMTUDDocker(t *testing.T) {
	image := os.Getenv("LAZGATE_MTU_DOCKER_IMAGE")
	if image == "" {
		t.Skip("set LAZGATE_MTU_DOCKER_IMAGE to a disposable Ubuntu systemd image with UFW, ipset, tcpdump, Python and OpenSSL")
	}
	policy := Policy{Default: Tunnel, Rules: []Rule{
		{Kind: Network, Values: []string{"198.51.100.11/32", "2001:db8:5::11/128"}, Action: Direct},
	}}
	amnezia := LinuxSource{Name: "amnezia", Interface: "awg0", Policy: policy}
	masque := LinuxSource{Name: "masque", Interface: "masque0", LocalUser: "masque", Policy: policy}
	for _, tc := range []struct {
		name, awg, masque, ufw string
		sources                []LinuxSource
	}{
		{"amnezia-direct", "yes", "no", "no", []LinuxSource{amnezia}},
		{"masque-ufw", "no", "yes", "yes", []LinuxSource{masque}},
		{"both-ufw", "yes", "yes", "yes", []LinuxSource{amnezia, masque}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 65*time.Second)
			defer cancel()
			out, err := exec.CommandContext(ctx, "docker", "run", "--rm", "-d", "--network", "none", "--privileged", "--cgroupns=private",
				"--tmpfs", "/run", "--tmpfs", "/run/lock", "--entrypoint", "/sbin/init", image).CombinedOutput()
			if err != nil {
				t.Fatalf("start disposable fixture: %v\n%s", err, out)
			}
			id := strings.TrimSpace(string(out))
			t.Cleanup(func() { _ = exec.Command("docker", "stop", "-t", "5", id).Run() })
			routing, err := LinuxRoutingScript(tc.sources, nil, true)
			if err != nil {
				t.Fatal(err)
			}
			guard := FilterGuardScript(tc.sources, true)
			cmd := exec.CommandContext(ctx, "docker", "exec", "-i", id, "/bin/sh", "-es")
			cmd.Stdin = strings.NewReader(`for i in $(seq 1 50); do
 test ! -S /run/systemd/private || break
 sleep .1
done
state=$(systemctl is-system-running --wait || :)
case "$state" in running|degraded) ;; *) echo "Fixture systemd: $state"; exit 1;; esac
` +
				"with_ufw=" + tc.ufw + "\ncheck_awg=" + tc.awg + "\ncheck_masque=" + tc.masque + "\n" +
				mtuNetworkFixture + routing + routing + mtuTrafficFixture +
				"iptables -I FORWARD 1 -i awg0 -j ACCEPT\n" + guard + `
iptables -S FORWARD | awk '/^-A / {exit $0 != "-A FORWARD -j LZC_GUARD_IN"}'
if ip netns exec "$source" curl -ksSf --max-time 1 https://198.51.100.10:28443/payload >/dev/null; then
 echo 'payload bypassed transition guard' >&2
 exit 1
fi
for bin in iptables ip6tables; do
 test "$("$bin" -t mangle -S POSTROUTING | grep -c -- '-j LZC_MSS_OUT$')" -eq 1
 "$bin" -t mangle -C POSTROUTING -o lo -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --set-mss 1100
done
`)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("packet verification: %v\n%s", err, out)
			} else {
				t.Logf("%s", out)
			}
		})
	}
}

func TestEffectiveTunnelMTU(t *testing.T) {
	for _, tc := range []struct {
		name, raw      string
		path           tunnelPath
		ipv6           bool
		want, overhead int
		wantError      string
	}{
		{"exit limited", "MTU = 1280\nS4 = 16\n", tunnelPath{family: 4, linkMTU: 1500}, true, 1280, 76, ""},
		{"IPv4 link limited", "MTU = 1400\nS4 = 16\n", tunnelPath{family: 4, linkMTU: 1420}, true, 1344, 76, ""},
		{"IPv6 PMTU limited", "MTU = 1300\n# LazGate exit MTU = 1450\nS4 = 16\nContentPaddingAddition = 3-32\n", tunnelPath{family: 6, linkMTU: 1500, routeMTU: 1450}, true, 1322, 128, ""},
		{"unknown on jumbo link", "MTU = 9000\nRandomTrailers = on\n", tunnelPath{family: 6, linkMTU: 9000}, false, 1420, 80, ""},
		{"IPv6 inner minimum", "MTU = 1300\nS4 = 16\n", tunnelPath{family: 6, linkMTU: 1350}, true, 0, 96, "1280"},
		{"IPv4 inner minimum", "MTU = 1300\nS4 = 1400\n", tunnelPath{family: 4, linkMTU: 1500}, false, 0, 1460, "68"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := parseTunnelMTU([]byte(tc.raw), tc.ipv6)
			if err != nil {
				t.Fatal(err)
			}
			got, overhead, err := cfg.effective(tc.path, tc.ipv6)
			if tc.wantError == "" && err != nil || tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError)) {
				t.Fatalf("effective MTU error: %v", err)
			}
			if got != tc.want || overhead != tc.overhead {
				t.Fatalf("got %d (overhead %d)", got, overhead)
			}
			if err == nil {
				saved, err := parseTunnelMTU(cfg.withEffective(got), tc.ipv6)
				if err != nil || !saved.hasRequested || saved.requested != cfg.requested || saved.saved != got {
					t.Fatalf("saved MTU: %v %v", saved.saved, err)
				}
			}
		})
	}
}
