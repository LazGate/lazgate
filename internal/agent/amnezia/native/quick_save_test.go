package native

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestQuickSavePreservesAmpersands(t *testing.T) {
	dir := t.TempDir()
	quick := filepath.Join(dir, "awg-quick")
	// The same substitution used by awg-quick save in amneziawg-tools 3.1.
	script := "#!/bin/bash\n" + `[[ $1 == save && $2 == "fixture with spaces" ]] || exit 1
current_config=$'[Interface]\nListenPort = 443'
new_config=$'[Interface]\nPostUp = true && echo ok\nPostDown = echo bye\n'
echo "${current_config/\[Interface\]$'\n'/$new_config}"
`
	if err := os.WriteFile(quick, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{quick, "awg-quick"} {
		cmd := exec.Command("/bin/bash", "-c", quickSaveScript, "awg-save", name, "save", "fixture with spaces")
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
		got, err := cmd.CombinedOutput()
		if err != nil || string(got) != "[Interface]\nPostUp = true && echo ok\nPostDown = echo bye\nListenPort = 443\n" {
			t.Fatalf("save: %v %q", err, got)
		}
	}
}
