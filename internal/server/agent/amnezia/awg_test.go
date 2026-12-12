package amnezia

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net/netip"
	"strings"
	"testing"
	"time"

	awgconfig "laz/internal/common/protocol/amnezia/config"
	nativeawg "laz/internal/server/agent/amnezia/config"
	"laz/internal/server/agent/amnezia/native"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
)

func TestAWGInstallationKeepsPreparedIPv6Pool(t *testing.T) {
	nodeID := testUUID("preflight-node")
	ctx := provisioning.WithServerSnapshot(context.Background(), provisioning.ServerSnapshot{NodeID: nodeID})
	input := AWGRequest{NodeName: "VPN", SSHHost: "192.0.2.1", BootstrapPassword: "fixture-password",
		EndpointHost: "vpn.example", ListenPort: 51820, Subnet: "10.8.1.0/24", OutgoingIPv6: provisioning.IPv6On}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, public, private)
	if err != nil {
		t.Fatal(err)
	}
	installer := NewInstaller(networkRefreshStore{})
	installer.SetAgentServerCertPEM(string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})))
	state, err := installer.initialAWGState(ctx, input, "https://lazgate.example", "", "https://downloads.example")
	if err != nil {
		t.Fatal(err)
	}
	state.Config.OutgoingIPv6 = true
	networks, err := awgNetworks(state.Config)
	if err != nil {
		t.Fatal(err)
	}
	planned, err := awgconfig.TunnelIPv6(nodeID, "10.8.1.1")
	if err != nil || len(networks) != 2 || networks[1] != netip.PrefixFrom(planned, 64).Masked() {
		t.Fatalf("installed pools do not match preflight: %v, %v", networks, err)
	}
	if state.Identity.NodeID != nodeID {
		t.Fatalf("installer changed the node ID used in preflight: %s", state.Identity.NodeID)
	}
}

func TestAWGPollRebootResume(t *testing.T) {
	for _, tc := range []struct {
		name, out, next string
		failure         bool
	}{
		{"still running", "11111111-1111-4111-8111-111111111111\n2\nrunning\n", "awg.install.poll", false},
		{"SSH not reboot proof", "11111111-1111-4111-8111-111111111111\n2\n1\n", "awg.install.poll", false},
		{"reboot one", "22222222-2222-4222-8222-222222222222\n2\n1\n", "awg.install.launch", false},
		{"reboot two", "22222222-2222-4222-8222-222222222222\n3\n1\n", "awg.install.launch", false},
		{"complete", "11111111-1111-4111-8111-111111111111\n99\n0\n", "awg.install.ufw_rules", false},
		{"complete with removed state", "11111111-1111-4111-8111-111111111111\nabsent\n0\n", "awg.install.ufw_rules", false},
		{"missing state while running", "11111111-1111-4111-8111-111111111111\nabsent\nrunning\n", "awg.install.poll", false},
		{"missing state with failure", "11111111-1111-4111-8111-111111111111\nabsent\n42\n", "", true},
		{"unfinished state with zero exit", "11111111-1111-4111-8111-111111111111\n3\n0\n", "", true},
		{"DKMS failure", "11111111-1111-4111-8111-111111111111\n2\n42\n", "", true},
		{"corrupt state", "oops", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			i := &Installer{awgExecute: func(context.Context, AWGState, string) (string, error) { return tc.out, nil }}
			s := AWGState{BootID: "11111111-1111-4111-8111-111111111111", Deadline: time.Now().Add(time.Hour)}
			r, err := i.ExecuteAWGStep(context.Background(), "awg.install.poll", s)
			if (err != nil) != tc.failure || r.Next != tc.next {
				t.Fatalf("next=%q err=%v", r.Next, err)
			}
			if tc.next == "awg.install.launch" && r.State.BootID != "22222222-2222-4222-8222-222222222222" {
				t.Fatal("new boot ID not persisted")
			}
		})
	}
}

func TestAWGDisconnectAndLimits(t *testing.T) {
	i := &Installer{awgExecute: func(context.Context, AWGState, string) (string, error) {
		return "", &native.ConnectionError{Err: errors.New("EOF")}
	}}
	s := AWGState{Deadline: time.Now().Add(time.Hour)}
	r, err := i.ExecuteAWGStep(context.Background(), "awg.install.poll", s)
	if err != nil || r.Next != "awg.install.poll" || r.Wait == 0 {
		t.Fatalf("disconnect must poll: %+v %v", r, err)
	}
	s.Runs = 4
	if _, err = i.ExecuteAWGStep(context.Background(), "awg.install.launch", s); err == nil {
		t.Fatal("unbounded resume")
	}
	s.Deadline = time.Now().Add(-time.Minute)
	if _, err = i.ExecuteAWGStep(context.Background(), "awg.install.poll", s); err == nil || !strings.Contains(err.Error(), "REBOOT_TIMEOUT") {
		t.Fatal(err)
	}
}

func TestAWGImportRetainsServerIdentity(t *testing.T) {
	private, public, err := nativeawg.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	hpk, err := nativeawg.GeneratePresharedKey()
	if err != nil {
		t.Fatal(err)
	}
	raw := fmt.Sprintf("[Interface]\nPrivateKey = %s\nHeaderProtectionKey = %s\nContentPaddingAddition = 32-128\nAddress = 10.8.1.1/24\nListenPort = 51820\nMTU = 1280\nJc = 6\nJmin = 40\nJmax = 70\nS1 = 15\nS2 = 16\nS3 = 17\nS4 = 18\nH1 = 1\nH2 = 2\nH3 = 3\nH4 = 4\n[Peer]\nPrivateKey = WRONG\n", private, hpk)
	in := AWGInstallInput{Subnet: "10.8.1.0/24", EndpointHost: "vpn.example", ListenPort: 51820}
	c, err := importRawAWGConfig(raw, in)
	if err != nil {
		t.Fatal(err)
	}
	if c.ServerPrivateKey != private || c.ServerPublicKey != public || c.HeaderProtectionKey != hpk || c.MTU != 1280 || c.ContentPaddingAddition != "32-128" {
		t.Fatal("identity not retained")
	}
	for _, tc := range []struct{ subnet, address, first, last string }{
		{"10.8.0.0/16", "10.8.0.1/16", "10.8.0.2", "10.8.255.254"},
		{"10.8.1.128/25", "10.8.1.129/25", "10.8.1.130", "10.8.1.254"},
		{"10.8.1.252/30", "10.8.1.253/30", "10.8.1.254", "10.8.1.254"},
	} {
		input := in
		input.Subnet = tc.subnet
		config, err := importRawAWGConfig(strings.Replace(raw, "10.8.1.1/24", tc.address, 1), input)
		if err != nil {
			t.Fatalf("%s: %v", tc.subnet, err)
		}
		if config.FirstClientIPv4 != tc.first || config.LastClientIPv4 != tc.last {
			t.Fatalf("wrong imported pool for %s", tc.subnet)
		}
	}
	for _, bad := range []string{strings.Replace(raw, "S1 = 15", "S1 = 2", 1), strings.Replace(raw, "Address = 10.8.1.1/24", "Address = 10.9.0.1/24", 1), strings.Replace(raw, "[Peer]", "I1 = 1\n[Peer]", 1)} {
		if _, err := importRawAWGConfig(bad, in); err == nil {
			t.Fatal("accepted incompatible config")
		}
	}
}

func importRawAWGConfig(raw string, input AWGInstallInput) (model.AmneziaWGNodeConfig, error) {
	document, err := native.DecodeConfiguration(raw)
	if err != nil {
		return model.AmneziaWGNodeConfig{}, err
	}
	return importAWGConfig(document, input)
}

func TestAWGPollPreservesTransitionPriority(t *testing.T) {
	const oldBoot = "11111111-1111-4111-8111-111111111111"
	const newBoot = "22222222-2222-4222-8222-222222222222"
	for _, boot := range []string{oldBoot, newBoot} {
		for _, stage := range []string{"absent", "99", "2", "3", "4", "unknown"} {
			for _, exit := range []string{"running", "0", "1", "42", "unknown"} {
				// Freeze the original transition table, including unknown native values.
				wantNext := ""
				switch {
				case (stage == "absent" || stage == "99") && exit == "0":
					wantNext = "awg.install.ufw_rules"
				case boot != oldBoot && (stage == "2" || stage == "3"):
					wantNext = "awg.install.launch"
				case exit == "running" || ((stage == "2" || stage == "3") && exit == "1"):
					wantNext = "awg.install.poll"
				}
				i := &Installer{awgExecute: func(context.Context, AWGState, string) (string, error) {
					return boot + "\n" + stage + "\n" + exit + "\n", nil
				}}
				state := AWGState{BootID: oldBoot, Runs: 2, Deadline: time.Now().Add(time.Hour)}
				result, err := i.ExecuteAWGStep(context.Background(), "awg.install.poll", state)
				if result.Next != wantNext || (err != nil) != (wantNext == "") || result.State.Runs != 2 {
					t.Fatalf("%s/%s/%s: %+v %v", boot, stage, exit, result, err)
				}
				wantBoot := oldBoot
				if wantNext == "awg.install.launch" {
					wantBoot = boot
				}
				if result.State.BootID != wantBoot || (result.Wait == 10*time.Second) != (wantNext == "awg.install.poll") {
					t.Fatalf("changed state or wait: %+v", result)
				}
			}
		}
	}
}

func TestAWGPrepareOutputDoesNotSimulateReboot(t *testing.T) {
	const boot = "11111111-1111-4111-8111-111111111111"
	calls := 0
	i := &Installer{awgExecute: func(_ context.Context, _ AWGState, script string) (string, error) {
		calls++
		if calls == 1 {
			return "apt output\npackages installed\n" + boot + "\n", nil
		}
		return boot + "\n2\n1\n", nil
	}}
	prepared, err := i.ExecuteAWGStep(context.Background(), "awg.install.prepare", AWGState{Deadline: time.Now().Add(time.Hour)})
	if err != nil || prepared.State.BootID != boot || prepared.Next != "awg.install.launch" || calls != 1 {
		t.Fatalf("prepare: %+v %v", prepared, err)
	}
	polled, err := i.ExecuteAWGStep(context.Background(), "awg.install.poll", prepared.State)
	if err != nil || polled.Next != "awg.install.poll" || calls != 2 {
		t.Fatalf("false reboot: %+v %v", polled, err)
	}
	i.awgExecute = func(context.Context, AWGState, string) (string, error) {
		return "partial apt output", &native.ConnectionError{Err: errors.New("EOF")}
	}
	retried, err := i.ExecuteAWGStep(context.Background(), "awg.install.prepare", prepared.State)
	if err != nil || retried.Next != "awg.install.prepare" || retried.State.BootID != boot || retried.Wait != 10*time.Second {
		t.Fatalf("retry: %+v %v", retried, err)
	}
}
