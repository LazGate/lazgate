package provisioning

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"laz/internal/common/util"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestCertificateJobStructuredResults(t *testing.T) {
	for _, tc := range []struct {
		out                       string
		pending, problem, success bool
	}{
		{"RUNNING", true, false, false}, {"DONE", false, false, true},
		{`PROBLEM
{"type":"urn:ietf:params:acme:error:rateLimited","detail":"limit","status":429,"retry_at":"2027-01-02T03:04:05Z"}`, false, true, false},
		{"FAILED\n1\nrate limit", false, false, false},
	} {
		err := CertificateJob(context.Background(), func(context.Context, string) (string, error) { return tc.out, nil }, util.New(), "true")
		var problem *ACMEProblem
		if errors.Is(err, ErrCertificatePending) != tc.pending || errors.As(err, &problem) != tc.problem || (err == nil) != tc.success {
			t.Fatalf("%q: %v", tc.out, err)
		}
		if problem != nil && !problem.RetryAt.Equal(time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)) {
			t.Fatal(problem)
		}
	}
}

func TestCertificateHookUsesItsProfile(t *testing.T) {
	for _, profile := range []string{"hysteria", "masque"} {
		script, err := CertificateScript(profile, "xn--bcher-kva.example", true)
		if err != nil {
			t.Fatal(err)
		}
		match := regexp.MustCompile(`printf '%s' '([^']+)'`).FindStringSubmatch(script)
		if len(match) != 2 {
			t.Fatal("missing hook")
		}
		raw, err := base64.StdEncoding.DecodeString(match[1])
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "-g "+profile) || !strings.Contains(string(raw), "/etc/"+profile+"/certs/server.key") {
			t.Fatalf("wrong profile in hook: %s", raw)
		}
		if strings.Contains(script, "--force-renewal") {
			t.Fatal("replay creates new orders")
		}
	}
}

func TestACMEObserverReadsHTTPRetryAfter(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 required")
	}
	for _, retry := range []string{"Tue, 01 Dec 2026 15:00:00 GMT", "120", "", "invalid"} {
		t.Run(retry, func(t *testing.T) {
			dir := t.TempDir()
			files := map[string]string{
				"requests/__init__.py": "", "requests/sessions.py": `class Response:
    status_code=429
    headers={'Content-Type':'application/problem+json','Retry-After':` + strconvQuote(retry) + `}
    def json(self): return {'type':'urn:ietf:params:acme:error:rateLimited','detail':'quota','secret':'never stored'}
class Session:
    def send(self,request,**kwargs): return Response()
`,
				"certbot/__init__.py": "", "certbot/main.py": `def main(args):
    import requests.sessions
    requests.sessions.Session().send(None)
    return 1
`, "observer.py": certbotObserver,
			}
			for name, value := range files {
				file := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command(python, "observer.py")
			cmd.Dir = dir
			if err := cmd.Run(); err == nil {
				t.Fatal("lost certbot exit status")
			}
			raw, err := os.ReadFile(filepath.Join(dir, "problem.json"))
			if err != nil {
				t.Fatal(err)
			}
			var p ACMEProblem
			if err = json.Unmarshal(raw, &p); err != nil {
				t.Fatal(err)
			}
			if p.HTTPStatus != 429 || strings.Contains(string(raw), "never stored") {
				t.Fatal(string(raw))
			}
			if (retry == "" || retry == "invalid") != p.RetryAt.IsZero() {
				t.Fatal(p)
			}
			if retry == "120" && time.Until(p.RetryAt) < 110*time.Second {
				t.Fatal(p)
			}
		})
	}
}
func strconvQuote(s string) string { b, _ := json.Marshal(s); return string(b) }

func TestCertificateJobSurvivesLostAcknowledgement(t *testing.T) {
	if os.Getenv("LAZ_TEST_CERTIFICATE_JOBS") != "1" {
		t.Skip("isolated Docker fixture is opt-in")
	}
	dir := t.TempDir()
	id := util.New()
	files := map[string]string{
		"symlink-parent.sh": InitialFile("/fixture/linked/child/key", "secret", "600", "root", "root"),
		"initial.sh":        InitialFile("/fixture/config", "desired\n", "600", "root", "root"),
		"first.sh":          CertificateJobScript(id, "echo attempt >>/fixture/orders\nexit 0"),
		"failed.sh":         CertificateJobScript(id, "echo attempt >>/fixture/failed-orders\nexit 7"),
		"retry.sh":          CertificateJobScript(id, "echo attempt >>/fixture/failed-orders\nexit 7", util.New()),
		"systemctl": `#!/bin/sh
case "$1" in
 start) unit=$3; path=$(sed -n 's|^ExecStart=/bin/sh ||p' "/etc/systemd/system/$unit"); /bin/sh "$path" || true;;
 is-active) exit 3;;
 show) echo inactive;;
esac
exit 0
`,
		"check.sh": `set -eu
export PATH=/fixture:$PATH
sh /fixture/initial.sh
inode=$(stat -c %i /fixture/config)
sh /fixture/initial.sh
test "$(stat -c %i /fixture/config)" = "$inode"
printf 'foreign\n' >/fixture/config
if sh /fixture/initial.sh; then exit 1; fi
test "$(cat /fixture/config)" = foreign
rm /fixture/config
ln -s /fixture/orders /fixture/config
if sh /fixture/initial.sh; then exit 1; fi
# Both an immediate and an ancestral parent symlink must be rejected.
rm /fixture/config
mkdir -p /fixture/real/child
ln -s /fixture/real /fixture/linked
if sh /fixture/symlink-parent.sh; then exit 1; fi
test ! -e /fixture/real/child/key
sh /fixture/first.sh | grep -qx RUNNING
# The server loses the first acknowledgement, then redelivers the same action.
sh /fixture/first.sh | grep -qx DONE
test "$(wc -l </fixture/orders)" = 1
sh /fixture/failed.sh | grep -qx RUNNING
sh /fixture/failed.sh | grep -qx FAILED
test "$(wc -l </fixture/failed-orders)" = 1
sh /fixture/retry.sh | grep -qx RUNNING
sh /fixture/retry.sh | grep -qx FAILED
test "$(wc -l </fixture/failed-orders)" = 2
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("docker", "run", "--rm", "--network", "none", "-v", dir+":/fixture", "ubuntu:24.04", "sh", "/fixture/check.sh")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("isolated job: %v: %s", err, out)
	}
}

func TestCertificateCancellationWaitsForQueuedSystemdJob(t *testing.T) {
	for _, tc := range []struct {
		name, state   string
		pending, fail bool
	}{
		{"queued", "LoadState=loaded\nActiveState=inactive\nJob=42 /org/freedesktop/systemd1/job/42", true, false},
		{"stopped", "LoadState=loaded\nActiveState=inactive\nJob=0", false, false},
		{"unknown", "LoadState=loaded\nActiveState=inactive", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			id := util.New()
			if err := os.WriteFile(filepath.Join(dir, "lazgate-certificate-"+id.String()+"-fixture.service"), nil, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "systemctl"), []byte("#!/bin/sh\nif test \"$1\" = show; then printf '%s\\n' \"$UNIT_STATE\"; else touch \"$DISABLED\"; fi\n"), 0700); err != nil {
				t.Fatal(err)
			}
			err := AwaitCertificateCancellation(context.Background(), func(_ context.Context, script string) (string, error) {
				cmd := exec.Command("sh", "-s")
				cmd.Stdin = strings.NewReader(strings.ReplaceAll(script, "/etc/systemd/system", dir))
				cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "UNIT_STATE="+tc.state, "DISABLED="+dir+"/disabled")
				out, err := cmd.CombinedOutput()
				return string(out), err
			}, id)
			if errors.Is(err, ErrCertificatePending) != tc.pending || (err != nil && !errors.Is(err, ErrCertificatePending)) != tc.fail {
				t.Fatal(err)
			}
			_, disabled := os.Stat(dir + "/disabled")
			if (disabled == nil) != (!tc.pending && !tc.fail) {
				t.Fatal("disabled before observing stop")
			}
		})
	}
}

func TestCertificateScriptPreservesRequestedDomain(t *testing.T) {
	const domain = "lazgate-masque.example"
	for _, profile := range []string{"hysteria", "masque"} {
		t.Run(profile, func(t *testing.T) {
			for _, shared := range []bool{false, true} {
				script, err := CertificateScript(profile, domain, shared)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(script, " -d '"+domain+"'\n") || !strings.Contains(script, "--cert-name lazgate-"+profile+"-") {
					t.Fatalf("wrong Certbot domain or certificate profile (shared Caddy: %t)", shared)
				}
			}
		})
	}
}
