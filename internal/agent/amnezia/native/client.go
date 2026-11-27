package native

import (
	"laz/internal/agent/common/command"
	"net/http"
	"path/filepath"
)

type Client struct {
	firewallStatePath string
	firewallExecute   FirewallExecutor
	geoHTTP           *http.Client
	runtime           *command.Runtime
	iface             string
	logLines          int
	service           string
	awgBinary         string
	useSudo           bool
	configPath        string
	bootConfigPath    string
}

func New(options Options) *Client {
	o := options.normalized()
	return &Client{
		runtime: o.Runtime, iface: o.InterfaceName, logLines: o.LogLines,
		service: o.ServiceName, awgBinary: o.AWGBinaryPath, useSudo: o.UseSudo,
		configPath: o.ConfigPath, bootConfigPath: o.BootConfigPath,
		firewallStatePath: o.FirewallStatePath, firewallExecute: o.FirewallExecutor, geoHTTP: o.GeoHTTP,
	}
}

func (c *Client) execArgv(args ...string) []string {
	if len(args) > 0 && args[0] == "awg-quick" && filepath.IsAbs(c.awgBinary) {
		args[0] = filepath.Join(filepath.Dir(c.awgBinary), "awg-quick")
	}
	if len(args) > 0 && args[0] == "awg" {
		args[0] = c.awgBinary
	}
	if c.useSudo {
		return append([]string{"sudo", "-n"}, args...)
	}
	return append([]string(nil), args...)
}
