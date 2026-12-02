package uninstall

import (
	"laz/internal/common/util"
	"os/exec"
	"strings"
	"testing"
)

func TestVersionedScriptsParse(t *testing.T) {
	for _, component := range []Component{Hysteria, Amnezia, Masque, Cascade, Caddy, AmneziaModule, AmneziaTools} {
		t.Run(string(component), func(t *testing.T) {
			source, err := Script(component)
			if err != nil {
				t.Fatal(err)
			}
			cleanup, err := CleanupScript(component, util.New())
			if err != nil {
				t.Fatal(err)
			}
			scripts := []string{source, PrepareScript(component), FinishScript(component), cleanup}
			if component == Hysteria || component == Amnezia || component == Masque {
				scripts = append(scripts, PrepareInstallationScript(component, util.New()))
			}
			for _, script := range scripts {
				cmd := exec.Command("sh", "-n")
				cmd.Stdin = strings.NewReader(script)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("shell syntax: %v: %s", err, out)
				}
			}
		})
	}
}
func TestNewestFirst(t *testing.T) {
	got, err := VersionsNewestFirst([]Version{"1.9.0", "2.0.0", "1.10.0"})
	if err != nil || len(got) != 3 || got[0] != "2.0.0" || got[1] != "1.10.0" {
		t.Fatalf("%v %v", got, err)
	}
	for _, version := range []Version{"../evil", "1.0.0/evil", "01.0.0"} {
		if _, err := version.Path(Caddy); err == nil {
			t.Fatal(version)
		}
	}
}
func TestHostProcedureContracts(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 unavailable")
	}
	cmd := exec.Command(python, "-B", "host_test.py")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("host contract: %v\n%s", err, out)
	}
}

func TestEmbeddedContractMatchesDelivery(t *testing.T) {
	if !strings.Contains(hostSource, "VERSION = '"+string(ProcedureVersion)+"'") {
		t.Fatal("Python/Go procedure versions diverged")
	}
	if !strings.Contains(hostSource, "LOCK = '"+HostLock+"'") || !strings.Contains(HostLockScript, HostLock) {
		t.Fatal("host execution locks diverged")
	}
}
