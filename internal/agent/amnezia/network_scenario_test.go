package amnezia

import (
	"context"
	"errors"
	"laz/internal/agent/amnezia/native"
	container "laz/internal/agent/common/command"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type normalizedFirewallRunner struct{ argvs [][]string }

func TestIPv6TunnelNetworkPersistsAndCanBeDisabled(t *testing.T) {
	host := filepath.Join(t.TempDir(), "awg0.conf")
	if err := os.WriteFile(host, []byte("[Interface]\nAddress = 10.8.1.1/24\nListenPort = 51820\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runner := &normalizedFirewallRunner{}
	f := newTestVPN(native.Options{BootConfigPath: host, Runtime: container.New(container.WithRunner(runner))})
	if err := f.applyHostNetwork(context.Background(), HostNetworkConfig{Address: "10.8.1.1/24", IPv6Address: "fd12:3456::1/64", ListenPort: 51820}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(host)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Address = 10.8.1.1/24, fd12:3456::1/64", "net.ipv6.conf.all.forwarding=1", "ip6tables -t nat -I POSTROUTING -s fd12:3456::/64", "ip6tables -I FORWARD -i awg0 -s fd12:3456::/64", "ip6tables -t nat -D POSTROUTING"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("missing %s in %s", want, raw)
		}
	}
	if err := f.applyHostNetwork(context.Background(), HostNetworkConfig{Address: "10.8.1.1/24", ListenPort: 51820}); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(host)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "fd12:") || strings.Contains(string(raw), "ip6tables -t nat") {
		t.Fatalf("IPv6 tunnel retained: %s", raw)
	}
}

func (r *normalizedFirewallRunner) Run(_ context.Context, argv []string, _ []byte, _ int) (container.Result, error) {
	r.argvs = append(r.argvs, append([]string(nil), argv...))
	if slices.Contains(argv, "sysctl") {
		return container.Result{Stdout: "0\n"}, nil
	}
	if slices.Contains(argv, "-S") {
		if slices.Contains(argv, "ip6tables") {
			return container.Result{}, nil
		}
		return container.Result{Stdout: `-A INPUT -p udp -m udp --dport 51900 -m comment --comment "lazgate-awg" -j ACCEPT
-A INPUT -p udp -m udp --dport 51820 -m comment --comment "lazgate-awg" -j ACCEPT
-A FORWARD -s 10.8.0.0/23 -i awg0 -m comment --comment "lazgate-awg" -j ACCEPT
-A INPUT -p tcp --dport 22 -j ACCEPT
`}, nil
	}
	return container.Result{}, nil
}

func TestFirewallCleanupUnderstandsNormalizedRules(t *testing.T) {
	host := filepath.Join(t.TempDir(), "awg0.conf")
	if err := os.WriteFile(host, []byte("[Interface]\nAddress = 10.8.1.1/23\nListenPort = 51820\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runner := &normalizedFirewallRunner{}
	f := newTestVPN(native.Options{BootConfigPath: host, Runtime: container.New(container.WithRunner(runner))})
	if err := f.applyHostNetwork(context.Background(), HostNetworkConfig{Address: "10.8.1.1/23", ListenPort: 51900}); err != nil {
		t.Fatal(err)
	}
	removedOld := false
	for _, args := range runner.argvs {
		if !slices.Contains(args, "-D") {
			continue
		}
		line := strings.Join(args, " ")
		if strings.Contains(line, "51900") || strings.Contains(line, "-D FORWARD") || strings.Contains(line, "--dport 22") {
			t.Fatalf("removed current or unrelated rule: %s", line)
		}
		removedOld = removedOld || strings.Contains(line, "51820")
	}
	if !removedOld {
		t.Fatal("old owned port rule retained")
	}
	v6 := false
	for _, args := range runner.argvs {
		v6 = v6 || (slices.Contains(args, "ip6tables") && slices.Contains(args, "51900") && slices.Contains(args, "-C"))
	}
	if !v6 {
		t.Fatal("IPv6 UDP endpoint was not configured")
	}
	boot, err := os.ReadFile(host)
	if err != nil || !strings.Contains(string(boot), "ip6tables -I INPUT") || !strings.Contains(string(boot), "disable_ipv6") {
		t.Fatal("IPv6 rule was not persisted conditionally", err)
	}
}

func TestSettingsPersistNativeAndBootConfiguration(t *testing.T) {
	path := snapshotFixture(t)
	host := filepath.Join(t.TempDir(), "awg0.conf")
	if err := os.WriteFile(host, []byte("[Interface]\nPrivateKey = old\nAddress = 10.8.1.1/24\nListenPort = 51820\n[Peer]\nPublicKey = keep-peer\nAllowedIPs = 10.8.1.2/32\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{showconf: "[Interface]\nPrivateKey = tool-private\nHeaderProtectionKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAE=\nListenPort = 51900\nH1 = 100-200\nI1 = <r 2><b 0x1234>\nRekeyTimeout = 2-5\n"}
	f := newTestVPN(native.Options{ConfigPath: path, BootConfigPath: host, Runtime: container.New(container.WithRunner(runner))})
	c := Configuration{InterfaceConfig: native.InterfaceConfig{PrivateKey: "new-private", HeaderProtectionKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAE=", ListenPort: 51900, S1: 12, S2: 12, S3: 12, S4: 12, H1: "100-200", H2: "2", H3: "3", H4: "4", I1: "<r 2><b 0x1234>", Timings: map[string]string{"RekeyTimeout": "2-5"}, RandomTrailers: true}, Address: "10.8.1.1/23"}
	if err := f.SetInterfaceConfig(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{path} {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, expected := range []string{"tool-private", "100-200", "<r 2><b 0x1234>", "2-5", "51900"} {
			if !strings.Contains(string(data), expected) {
				t.Fatalf("%s missing %s", p, expected)
			}
		}
		stat, _ := os.Stat(p)
		if stat.Mode().Perm() != 0600 {
			t.Fatal("insecure mode")
		}
	}
	boot, _ := os.ReadFile(host)
	if strings.Contains(string(boot), "PostUp = `") || strings.Contains(string(boot), "PostDown = `") {
		t.Fatal("deployment hooks must remain literal shell commands")
	}
	if !strings.Contains(string(boot), "PrivateKey") || strings.Contains(string(boot), "new-private") || strings.Contains(string(boot), "100-200") {
		t.Fatal("deployment must not write protocol fields")
	}
	save := runner.argvs[len(runner.argvs)-1]
	if len(save) != 7 || !slices.Equal(save[4:6], []string{"awg-quick", "save"}) || filepath.Base(save[6]) != "awg0.conf" || save[6] == host {
		t.Fatal("boot protocol config must be saved by awg-quick")
	}
	if !strings.Contains(string(boot), "10.8.1.1/23") || !strings.Contains(string(boot), "lazgate-awg") || !strings.Contains(string(boot), "keep-peer") {
		t.Fatal("boot config lost network or peers")
	}
}

func TestFailedInterfaceApplyKeepsPreviousDurableSettings(t *testing.T) {
	path := snapshotFixture(t)
	before := readSnapshot(t, path)
	f := newTestVPN(native.Options{ConfigPath: path, Runtime: container.New(container.WithRunner(&fakeRunner{errs: []error{errors.New("runtime failed")}}))})
	err := f.SetInterfaceConfig(context.Background(), Configuration{InterfaceConfig: native.InterfaceConfig{PrivateKey: "new-private", HeaderProtectionKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAE=", ListenPort: 51820, S1: 12, S2: 12, S3: 12, S4: 12}, Address: "10.8.1.1/24"})
	if err == nil || readSnapshot(t, path) != before {
		t.Fatal("failed apply modified durable settings")
	}
}

func TestPeerCommandsSaveThroughQuickTool(t *testing.T) {
	for _, operation := range []struct {
		name string
		run  func(*localVPN) error
	}{
		{"create", func(f *localVPN) error {
			return f.SetPeer(context.Background(), "peer", native.PeerOptions{AllowedIPs: []string{"10.8.1.2/32"}})
		}},
		{"block", func(f *localVPN) error {
			return f.SetPeer(context.Background(), "peer", native.PeerOptions{AllowedIPs: []string{"0.0.0.0/32"}})
		}},
		{"delete", func(f *localVPN) error { return f.RemovePeer(context.Background(), "peer") }},
	} {
		t.Run(operation.name, func(t *testing.T) {
			runner := &fakeRunner{}
			host := filepath.Join(t.TempDir(), "awg0.conf")
			if err := os.WriteFile(host, []byte("[Interface]\nI1 = <r 1>\nI2 = \nI5=\n[Peer]\nPublicKey = keep\n"), 0600); err != nil {
				t.Fatal(err)
			}
			f := newTestVPN(native.Options{BootConfigPath: host, Runtime: container.New(container.WithRunner(runner)), AWGBinaryPath: "/usr/local/bin/awg", UseSudo: true})
			if err := operation.run(f); err != nil {
				t.Fatal(err)
			}
			save := runner.argvs[len(runner.argvs)-2]
			staged := save[len(save)-1]
			if filepath.Base(staged) != "awg0.conf" || staged == host {
				t.Fatal("save must be staged")
			}
			if _, err := os.Stat(staged); !os.IsNotExist(err) {
				t.Fatal("temporary boot file retained")
			}
			if got, err := os.ReadFile(host); err != nil || string(got) != "[Interface]\nI1 = <r 1>\n[Peer]\nPublicKey = keep\n" {
				t.Fatal("invalid boot file")
			}
			want := []string{"sudo", "-n", "/bin/bash", "-c", save[4], "awg-save", "/usr/local/bin/awg-quick", "save", staged}
			if !slices.Equal(runner.argvs[len(runner.argvs)-2], want) {
				t.Fatalf("missing native save: %q", runner.argvs)
			}
			ownership := runner.argvs[len(runner.argvs)-1]
			if len(ownership) != 5 || ownership[2] != "chown" || ownership[4] != staged {
				t.Fatalf("saved configuration must remain accessible to the agent: %q", ownership)
			}
			runner.saveError = errors.New("save failed")
			if err := operation.run(f); err == nil {
				t.Fatal("save failure ignored")
			}
		})
	}
}

func TestShowconfFailurePreservesDesiredSnapshot(t *testing.T) {
	path := snapshotFixture(t)
	before := readSnapshot(t, path)
	runner := &fakeRunner{showconf: "invalid native output"}
	f := newTestVPN(native.Options{ConfigPath: path, Runtime: container.New(container.WithRunner(runner))})
	if err := f.SnapshotInterface(context.Background()); err == nil {
		t.Fatal("invalid showconf accepted")
	}
	if readSnapshot(t, path) != before {
		t.Fatal("showconf failure changed desired snapshot")
	}
}
