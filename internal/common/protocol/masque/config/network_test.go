package config

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTUNRoutesWaitForKernel(t *testing.T) {
	for _, test := range []struct {
		name       string
		ipv6       bool
		persistent bool
		attempts   int
		v6Calls    int
	}{
		{name: "IPv6 temporarily rejected", ipv6: true, attempts: 2, v6Calls: 2},
		{name: "IPv4 only", attempts: 1},
		{name: "routes never ready", ipv6: true, persistent: true, attempts: 30},
	} {
		t.Run(test.name, func(t *testing.T) {
			settings := Defaults()
			settings.IP.Enabled = true
			install, err := NetworkInstallScript(settings, test.ipv6)
			if err != nil {
				t.Fatal(err)
			}
			_, encoded, ok := strings.Cut(install, "printf '%s' '")
			if !ok {
				t.Fatal("missing network script")
			}
			encoded, _, _ = strings.Cut(encoded, "'")
			script, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil {
				t.Fatal(err)
			}

			dir := t.TempDir()
			trace := filepath.Join(dir, "calls")
			for name, stub := range map[string]string{
				"ip": `#!/bin/sh
printf '%s\n' "$*" >> "$ROUTE_TRACE"
if [ "$ROUTE_FAIL" = true ]; then
    echo 'Device for nexthop is not up' >&2
    exit 2
fi
if [ "$1" = -6 ] && [ ! -e "$ROUTE_TRACE.ready" ]; then
    touch "$ROUTE_TRACE.ready"
    echo 'Device for nexthop is not up' >&2
    exit 2
fi
`,
				"sleep": "#!/bin/sh\nexit 0\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(stub), 0700); err != nil {
					t.Fatal(err)
				}
			}
			fail := "false"
			if test.persistent {
				fail = "true"
			}
			cmd := exec.Command("sh", "-s", "--", "routes")
			cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"), "ROUTE_TRACE="+trace, "ROUTE_FAIL="+fail)
			cmd.Stdin = strings.NewReader(string(script))
			output, err := cmd.CombinedOutput()
			if test.persistent {
				if err == nil || !strings.Contains(string(output), "Device for nexthop is not up") {
					t.Fatalf("expected the kernel error after retrying: %v\n%s", err, output)
				}
			} else if err != nil {
				t.Fatalf("route setup failed: %v\n%s", err, output)
			}
			calls, err := os.ReadFile(trace)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(string(calls), "-4 route replace ") != test.attempts ||
				strings.Count(string(calls), "-6 route replace ") != test.v6Calls {
				t.Fatalf("unexpected route attempts:\n%s", calls)
			}
		})
	}
}
