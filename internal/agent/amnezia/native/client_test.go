package native

import (
	"context"
	container "laz/internal/agent/common/command"
	"reflect"
	"testing"
)

func TestFacadeCommandArgvConstruction(t *testing.T) {
	runner := &fakeRunner{results: []container.Result{{Stdout: goldenDump}, {Stdout: "running\n"}, {Stdout: "logs\n"}}}
	facade := New(Options{Runtime: container.New(container.WithRunner(runner))})
	if _, err := facade.ShowDump(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := applyPeer(facade, context.Background(), "peer", PeerOptions{AllowedIPs: []string{"10.0.0.2/32"}}); err != nil {
		t.Fatal(err)
	}
	if err := facade.RemovePeer(context.Background(), "peer"); err != nil {
		t.Fatal(err)
	}
	if err := facade.Restart(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := facade.Status(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := facade.Logs(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"awg", "show", "awg0", "dump"},
		{"awg", "set", "awg0", "peer", "peer", "allowed-ips", "10.0.0.2/32"},
		{"awg", "set", "awg0", "peer", "peer", "remove"},
		{"systemctl", "restart", "awg-quick@awg0.service"},
		{"systemctl", "show", "--property=ActiveState", "--value", "awg-quick@awg0.service"},
		{"journalctl", "--unit", "awg-quick@awg0.service", "--lines", "80", "--no-pager"},
	}
	if !reflect.DeepEqual(runner.argvs, want) {
		t.Fatalf("argvs = %#v, want %#v", runner.argvs, want)
	}
}

func TestFacadeUsesConfiguredBinaryAndInterface(t *testing.T) {
	runner := &fakeRunner{results: []container.Result{{Stdout: goldenDump}}}
	facade := New(Options{Runtime: container.New(container.WithRunner(runner)), AWGBinaryPath: "/usr/local/bin/awg", UseSudo: true, InterfaceName: "awg7"})
	if _, err := facade.ShowDump(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"sudo", "-n", "/usr/local/bin/awg", "show", "awg7", "dump"}}
	if !reflect.DeepEqual(runner.argvs, want) {
		t.Fatalf("argvs = %#v, want %#v", runner.argvs, want)
	}
}
