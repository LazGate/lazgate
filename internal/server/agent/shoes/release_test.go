package shoes

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"laz/internal/common/util"
)

func TestForkUpdate(t *testing.T) {
	script, err := updateScript("https://example.org/test", util.New(), util.New())
	if err != nil {
		t.Fatal(err)
	}
	validate := exec.Command("sh", "-n")
	validate.Stdin = strings.NewReader(script)
	if out, err := validate.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	// Only exercise the swap and recovery code with a fake service in a private directory.
	for _, fail := range []bool{false, true} {
		dir := t.TempDir()
		write := func(name, value string) {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0755); err != nil {
				t.Fatal(err)
			}
		}
		write("shoes", "previous")
		if err := os.Mkdir(filepath.Join(dir, "tmp"), 0700); err != nil {
			t.Fatal(err)
		}
		write("tmp/latest", "next")
		q := `set -eu
bin=shoes
asset=latest
tmp=tmp
healthy(){ test "$(cat "$bin")" = previous || test "$FAIL_CHECK" = no; }
systemctl(){ echo "$*" >>events; }
`
		body := replaceFork[strings.Index(replaceFork, "if cmp -s"):]
		body = strings.ReplaceAll(body, "/usr/local/bin/", "./")
		body = strings.ReplaceAll(body, "-o root -g root ", "")
		cmd := exec.Command("sh", "-ec", q+body)
		cmd.Dir = dir
		target, flag := "next", "no"
		if fail {
			target, flag = "previous", "yes"
		}
		cmd.Env = append(os.Environ(), "FAIL_CHECK="+flag)
		out, e := cmd.CombinedOutput()
		b, err := os.ReadFile(filepath.Join(dir, "shoes"))
		if err != nil || (e != nil) != fail || string(b) != target {
			t.Fatalf("failure=%v state=%q error=%v %s", fail, b, e, out)
		}
	}
}
