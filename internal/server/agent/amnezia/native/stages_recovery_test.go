package native

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"laz/internal/common/util"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"laz/internal/server/agent/provisioning"
)

type moduleFixture struct {
	t                  *testing.T
	work, bin, modules string
}

func newModuleFixture(t *testing.T) *moduleFixture {
	t.Helper()
	work := t.TempDir()
	f := &moduleFixture{t: t, work: work, bin: filepath.Join(work, "bin"), modules: filepath.Join(work, "modules")}
	for _, dir := range []string{f.bin, f.modules, filepath.Join(work, "source")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	hashTool, err := exec.LookPath("sha256sum")
	hashArgs := ""
	if err != nil {
		hashTool, err = exec.LookPath("shasum")
		hashArgs = " -a 256"
	}
	if err != nil {
		t.Fatal("SHA-256 tool unavailable", err)
	}
	f.write("bin/sha256sum", "#!/bin/sh\nexec "+util.ShellQuote(hashTool)+hashArgs+" \"$@\"\n")
	return f
}
func (f *moduleFixture) write(name, value string) {
	f.t.Helper()
	path := filepath.Join(f.work, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0700); err != nil {
		f.t.Fatal(err)
	}
}
func (f *moduleFixture) run(script string) (string, error) {
	f.t.Helper()
	cmd := exec.Command("sh", "-ec", strings.ReplaceAll(script, "/lib/modules", f.modules))
	cmd.Dir = f.work
	cmd.Env = append(os.Environ(), "PATH="+f.bin+":"+os.Getenv("PATH"), "FIXTURE="+f.work)
	out, err := cmd.CombinedOutput()
	return string(out), err
}
func (f *moduleFixture) headers(kernel string) {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Join(f.modules, kernel, "build/include"), 0700); err != nil {
		f.t.Fatal(err)
	}
}
func (f *moduleFixture) artifact(kernel string) {
	f.write("dkms/amneziawg/1.0.0/"+kernel+"/x86_64/module/amneziawg.ko", "fixture module")
}

func TestAWGArchiveContainsEachBuiltKernel(t *testing.T) {
	f := newModuleFixture(t)
	f.write("kernels", "6.8.0-147-generic\n6.8.0-155-generic\n")
	f.write("bin/uname", "#!/bin/sh\necho x86_64\n")
	f.write("bin/dkms", `#!/bin/sh
set -eu
# DKMS 3.0.11 cannot reliably include multiple kernels in one export.
test "$#" -eq 9
test "$1:$6:$8" = 'mktarball:-k:--archive'
kernel=$7
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
artifact="$dir/dkms_main_tree/$kernel/x86_64/module"
mkdir -p "$artifact" "$dir/dkms_source_tree"
printf '%s\n' "$kernel" > "$artifact/amneziawg.ko"
printf '%s\n' 'module source' > "$dir/dkms_source_tree/dkms.conf"
tar -czf "$9" -C "$dir" dkms_main_tree dkms_source_tree
`)
	if out, err := f.run(archiveAWGModules); err != nil {
		t.Fatalf("packaging failed: %v\n%s", err, out)
	}
	archive := filepath.Join(f.work, "package/usr/share/amneziawg-dkms/amneziawg-1.0.0.dkms.tar.gz")
	for member, want := range map[string]string{
		"dkms_main_tree/6.8.0-147-generic/x86_64/module/amneziawg.ko": "6.8.0-147-generic\n",
		"dkms_main_tree/6.8.0-155-generic/x86_64/module/amneziawg.ko": "6.8.0-155-generic\n",
		"dkms_source_tree/dkms.conf":                                  "module source\n",
	} {
		out, err := exec.Command("tar", "-xOzf", archive, member).CombinedOutput()
		if err != nil || string(out) != want {
			t.Errorf("unexpected archived member %s: %v\n%s", member, err, out)
		}
	}
}

func TestBuildVerificationRejectsChangedKernelInventory(t *testing.T) {
	f := newModuleFixture(t)
	f.write("bin/uname", "#!/bin/sh\ncase \"$1\" in -r) echo 6.8;; -m) echo x86_64;; esac\n")
	f.write("bin/dkms", "#!/bin/sh\necho 'amneziawg/1.0.0: built'\n")
	f.write("bin/modinfo", "#!/bin/sh\ncase \"$3\" in */6.8/*) echo '6.8 SMP';; */6.9/*) echo '6.9 SMP';; *) exit 1;; esac\n")
	f.write("source/amneziawg-1.0.0/source.c", "verified source")
	f.write("sources.sha256", fmt.Sprintf("%x  ./source.c\n", sha256.Sum256([]byte("verified source"))))
	f.write("module.deb", "verified package")
	f.write("module.sha256", fmt.Sprintf("%x  module.deb\n", sha256.Sum256([]byte("verified package"))))
	f.write("kernel", "6.8\n")
	f.write("architecture", "x86_64\n")
	f.headers("6.8")
	f.artifact("6.8")
	f.write("built-kernels", "6.8\n")
	var verify, installGuard string
	for _, stage := range ModuleStages(f.work) {
		if stage.ID == "build" {
			verify = stage.Actions[0].Verify
		}
		if stage.ID == "install" {
			// Run the actual pre-install guard without platform detection or APT.
			installGuard = strings.Replace(stage.Actions[0].Run, awgSelectPlatformScript(), "", 1)
			installGuard = strings.Replace(installGuard, provisioning.PackageRecovery, "exit 0\n", 1)
		}
	}
	if verify == "" {
		t.Fatal("missing build stage")
	}
	if out, err := f.run(verify); err != nil {
		t.Fatalf("initial verified build rejected: %v %s", err, out)
	}
	// The running kernel stays the same: only another header tree appears.
	f.headers("6.9")
	if out, err := f.run(installGuard); err == nil {
		t.Fatal("installation accepted the old kernel inventory", out)
	} else {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 75 {
			t.Fatalf("inventory race must remain retryable: %v %s", err, out)
		}
	}
	for n := 0; n < 2; n++ {
		if out, err := f.run(verify); err == nil {
			t.Fatalf("accepted previous build on retry %d: %s", n, out)
		}
	}
	raw, err := os.ReadFile(filepath.Join(f.work, "built-kernels"))
	if err != nil || string(raw) != "6.8\n" {
		t.Fatal("verification overwrote the build snapshot", string(raw), err)
	}
	// Even a declared new inventory is insufficient without the new artifact.
	f.write("built-kernels", "6.8\n6.9\n")
	if out, err := f.run(verify); err == nil {
		t.Fatal("accepted missing new kernel artifact", out)
	}
	f.artifact("6.9")
	for n := 0; n < 2; n++ {
		if out, err := f.run(verify); err != nil {
			t.Fatalf("rebuilt result rejected: %v %s", err, out)
		}
	}
	if out, err := f.run(installGuard); err != nil {
		t.Fatalf("installation still rejects the rebuilt inventory: %v %s", err, out)
	}
	if err := os.RemoveAll(filepath.Join(f.modules, "6.9")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.run(verify); err == nil {
		t.Fatal("removed kernel was not detected")
	}
}

func TestSourcePublicationRecoversInterruptedCopy(t *testing.T) {
	f := newModuleFixture(t)
	f.write("extracted/first.c", "first")
	f.write("extracted/second.c", "second")
	f.write("sources.sha256.next", fmt.Sprintf("%x  ./first.c\n%x  ./second.c\n", sha256.Sum256([]byte("first")), sha256.Sum256([]byte("second"))))
	cp, err := exec.LookPath("cp")
	if err != nil {
		t.Fatal(err)
	}
	f.write("interrupt", "")
	f.write("bin/cp", `#!/bin/sh
printf 'copy\n' >>"$FIXTURE/copies"
if test -f "$FIXTURE/interrupt"; then
 rm "$FIXTURE/interrupt"
 mkdir "$3"
 `+util.ShellQuote(cp)+` "$2/first.c" "$3/first.c"
 exit 99
fi
exec `+util.ShellQuote(cp)+` "$@"
`)
	f.write("bin/sync", "#!/bin/sh\nexit 0\n")
	script := "src=" + util.ShellQuote(filepath.Join(f.work, "extracted")) + "\n" + publishModuleSources(f.work)
	target := filepath.Join(f.work, "source/amneziawg-1.0.0")
	if _, err := f.run(script); err == nil {
		t.Fatal("expected interrupted copy")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("partial destination published", err)
	}
	if _, err := os.Stat(target + ".next/first.c"); err != nil {
		t.Fatal("fixture did not leave partial staging copy", err)
	}
	if out, err := f.run(script); err != nil {
		t.Fatalf("retry failed: %v %s", err, out)
	}
	for _, name := range []string{"first.c", "second.c"} {
		if _, err := os.Stat(filepath.Join(target, name)); err != nil {
			t.Fatal("incomplete published source", err)
		}
	}
	if _, err := os.Stat(target + ".next"); !os.IsNotExist(err) {
		t.Fatal("staging directory retained", err)
	}
	if out, err := f.run(script); err != nil {
		t.Fatalf("replay failed: %v %s", err, out)
	}
	copies, _ := os.ReadFile(filepath.Join(f.work, "copies"))
	if string(copies) != "copy\ncopy\n" {
		t.Fatal("replay copied confirmed source again", string(copies))
	}
	f.write("source/amneziawg-1.0.0/first.c", "foreign modification")
	if _, err := f.run(script); err == nil {
		t.Fatal("accepted or overwrote differing published source")
	}
	raw, _ := os.ReadFile(filepath.Join(target, "first.c"))
	if string(raw) != "foreign modification" {
		t.Fatal("overwrote published source")
	}
}
