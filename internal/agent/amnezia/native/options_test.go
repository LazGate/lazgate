package native

import (
	"context"
	"errors"
	"laz/internal/agent/common/command"
	"testing"
)

func TestOptionsPreserveDefaultsAndNormalization(t *testing.T) {
	for _, options := range []Options{{}, {InterfaceName: "  ", AWGBinaryPath: "\t", LogLines: -1}} {
		c := New(options)
		if c.iface != "awg0" || c.awgBinary != "awg" || c.logLines != 80 || c.runtime == nil || c.useSudo || c.serviceUnit() != "awg-quick@awg0.service" {
			t.Fatalf("changed defaults: %+v", c)
		}
	}
	runner := command.New()
	c := New(Options{InterfaceName: " awg7 ", AWGBinaryPath: " /custom/awg ", ServiceName: " custom.service ", LogLines: 7, Runtime: runner, ConfigPath: " snapshot ", BootConfigPath: " boot ", UseSudo: true})
	if c.iface != "awg7" || c.awgBinary != "/custom/awg" || c.serviceUnit() != "custom.service" || c.logLines != 7 || c.runtime != runner || c.configPath != " snapshot " || c.bootConfigPath != " boot " || !c.useSudo {
		t.Fatalf("changed options: %+v", c)
	}
	failure := errors.New("injected executor")
	c = New(Options{FirewallExecutor: func(context.Context, []string, []byte) error { return failure }})
	if err := c.InstallFirewall(context.Background(), FirewallState{}); !errors.Is(err, failure) {
		t.Fatalf("executor not injected: %v", err)
	}
}
