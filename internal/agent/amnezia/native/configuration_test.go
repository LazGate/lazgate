package native

import (
	"context"
	container "laz/internal/agent/common/command"
	"reflect"
	"strings"
	"testing"
)

func TestSetInterfaceConfigStreamsPrivateKeyAndAppliesCompleteInterface(t *testing.T) {
	runner := &fakeRunner{}
	facade := New(Options{Runtime: container.New(container.WithRunner(runner))})
	const headerKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAE="
	if err := applyInterface(facade, context.Background(), InterfaceConfig{PrivateKey: "server-private", HeaderProtectionKey: headerKey, ListenPort: 51820, JC: 1, JMin: 2, JMax: 3, S1: 12, S2: 13, S3: 14, S4: 15, H1: "8", H2: "9", H3: "10", H4: "11", I1: "<r 12>", I2: "<r 13>", I3: "<r 14>", I4: "<r 15>", I5: "<r 16>"}); err != nil {
		t.Fatal(err)
	}
	if len(runner.argvs) != 1 || !reflect.DeepEqual(runner.argvs[0][:2], []string{"sh", "-ceu"}) {
		t.Fatalf("unexpected argv: %#v", runner.argvs)
	}
	joined := strings.Join(runner.argvs[0], " ")
	for _, expected := range []string{"awg0", "listen-port 51820", "jc 1", "i5 <r 16>", "random-trailers off", "disable-cookies off"} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("argv missing %q: %q", expected, joined)
		}
	}
	if strings.Contains(joined, "server-private") || strings.Contains(joined, headerKey) || string(runner.stdins[0]) != "server-private\n"+headerKey+"\n" {
		t.Fatalf("private key transport is unsafe: argv=%q stdin=%q", joined, runner.stdins[0])
	}
	script := runner.argvs[0][2]
	for _, expected := range []string{"/dev/shm/lazgate-awg-key-", "private-key \"$key_path\""} {
		if !strings.Contains(script, expected) {
			t.Fatalf("script missing %q:\n%s", expected, script)
		}
	}

}

func TestInterfaceConfigRejectsInvalidProtectionBeforeExecution(t *testing.T) {
	for _, config := range []InterfaceConfig{
		{PrivateKey: "private", S1: 12, S2: 12, S3: 12, S4: 12},
		{PrivateKey: "private", HeaderProtectionKey: "bad", S1: 12, S2: 12, S3: 12, S4: 12},
		{PrivateKey: "private", HeaderProtectionKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAE=", S1: 11, S2: 12, S3: 12, S4: 12},
	} {
		runner := &fakeRunner{}
		facade := New(Options{Runtime: container.New(container.WithRunner(runner))})
		if err := applyInterface(facade, context.Background(), config); err == nil || len(runner.argvs) != 0 {
			t.Fatalf("err=%v calls=%d", err, len(runner.argvs))
		}
	}
}

func TestOmitOnlyEmptyInterfaceInstructions(t *testing.T) {
	raw := "[Interface]\nI1 = \nI2 = <r 2>\nI3=\t\nI4 = <b 0x1234>\nI5=\n[Peer]\nPublicKey = keep\n"
	cfg, err := parseSnapshot([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	want := "[Interface]\nI2 = <r 2>\nI4 = <b 0x1234>\n\n[Peer]\nPublicKey = keep\n\n"
	if string(encodeSnapshot(cfg)) != want {
		t.Fatal("unexpected syncconf snapshot")
	}
	boot := "[Interface]\r\nI1=\r\nPostUp = echo I2=\r\n# I3 =\r\n[Peer]\r\nI4="
	if string(cleanBootInstructions([]byte(boot))) != strings.Replace(boot, "I1=\r\n", "", 1) {
		t.Fatal("changed unrelated boot lines")
	}
}
