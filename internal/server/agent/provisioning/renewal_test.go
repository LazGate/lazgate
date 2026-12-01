package provisioning

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStandaloneRenewalRestoresOnlyPreviouslyActiveService(t *testing.T) {
	// Actual generated hooks run against a fake systemd service. This includes a
	// failed validation attempt: post is still called and must restore the service.
	for _, active := range []bool{false, true} {
		for _, success := range []bool{false, true} {
			dir := t.TempDir()
			write := func(name, body string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0700); err != nil {
					t.Fatal(err)
				}
			}
			replace := strings.NewReplacer("/run/lazgate-hysteria-renewal", dir+"/renew")
			write("pre", replace.Replace(hysteriaRenewPre))
			write("post", replace.Replace(hysteriaRenewPost))
			write("systemctl", `#!/bin/sh
case "$1" in
 is-active) test -f "$TEST_ROOT/active";;
 stop) rm "$TEST_ROOT/active"; echo stop >>"$TEST_ROOT/events";;
 start) touch "$TEST_ROOT/active"; echo start >>"$TEST_ROOT/events";;
 *) exit 1;;
esac
`)
			// install -o/-g are not used in the hook, so this fixture also runs on macOS.
			if active {
				write("active", "")
			}
			run := func(name string) {
				cmd := exec.Command("sh", filepath.Join(dir, name))
				cmd.Env = append(os.Environ(), "TEST_ROOT="+dir, "PATH="+dir+":"+os.Getenv("PATH"))
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%s: %v: %s", name, err, out)
				}
			}
			run("pre")
			if _, err := os.Stat(filepath.Join(dir, "active")); !os.IsNotExist(err) {
				t.Fatal("HTTP listener not stopped")
			}
			// A fake issuance result must not affect service restoration.
			if success {
				write("certificate", "renewed")
			}
			run("post")
			run("post")
			_, err := os.Stat(filepath.Join(dir, "active"))
			if (err == nil) != active {
				t.Fatal("changed initial service state")
			}
			events, _ := os.ReadFile(filepath.Join(dir, "events"))
			if active && string(events) != "stop\nstart\n" {
				t.Fatal(string(events))
			}
		}
	}
	standalone, _ := CertificateScript("hysteria", "vpn.example.com", false)
	for _, flag := range []string{"--pre-hook /etc/letsencrypt/lazgate-hysteria-hooks/pre", "--post-hook /etc/letsencrypt/lazgate-hysteria-hooks/post"} {
		if !strings.Contains(standalone, flag) {
			t.Fatal("renewal hook not persisted in Certbot options")
		}
	}
	for _, profile := range []string{"hysteria", "masque"} {
		shared, _ := CertificateScript(profile, "vpn.example.com", true)
		if strings.Contains(shared, "--pre-hook") {
			t.Fatal("shared Caddy service would be interrupted")
		}
	}
}
