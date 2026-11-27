package native

import (
	"context"
	container "laz/internal/agent/common/command"
	"reflect"
	"testing"
)

func TestNativeSystemdCommandsAndStatus(t *testing.T) {
	for _, service := range []string{"lab-awg", "lab-awg.service"} {
		runner := &fakeRunner{results: []container.Result{{Stdout: " Active \n"}}}
		facade := New(Options{Runtime: container.New(container.WithRunner(runner)), ServiceName: service, UseSudo: true})
		status, err := facade.Status(context.Background())
		if err != nil || status != "active" {
			t.Fatalf("status=%q err=%v", status, err)
		}
		if err := facade.Restart(context.Background()); err != nil {
			t.Fatal(err)
		}
		if _, err := facade.Logs(context.Background()); err != nil {
			t.Fatal(err)
		}
		want := [][]string{
			{"sudo", "-n", "systemctl", "show", "--property=ActiveState", "--value", "lab-awg.service"},
			{"sudo", "-n", "systemctl", "restart", "lab-awg.service"},
			{"sudo", "-n", "journalctl", "--unit", "lab-awg.service", "--lines", "80", "--no-pager"},
		}
		if !reflect.DeepEqual(runner.argvs, want) {
			t.Fatalf("argvs=%#v", runner.argvs)
		}
	}
}
