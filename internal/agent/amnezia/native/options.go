package native

import (
	"laz/internal/agent/common/command"
	"net/http"
	"strings"
)

const (
	DefaultInterface = "awg0"
	DefaultLogLines  = 80
)

// Options configures native commands and their execution dependencies.
type Options struct {
	InterfaceName     string
	ConfigPath        string
	BootConfigPath    string
	ServiceName       string
	AWGBinaryPath     string
	UseSudo           bool
	LogLines          int
	Runtime           *command.Runtime
	FirewallStatePath string
	FirewallExecutor  FirewallExecutor
	GeoHTTP           *http.Client
}

func (o Options) normalized() Options {
	o.InterfaceName = strings.TrimSpace(o.InterfaceName)
	if o.InterfaceName == "" {
		o.InterfaceName = DefaultInterface
	}
	o.AWGBinaryPath = strings.TrimSpace(o.AWGBinaryPath)
	if o.AWGBinaryPath == "" {
		o.AWGBinaryPath = "awg"
	}
	o.ServiceName = strings.TrimSpace(o.ServiceName)
	if o.LogLines <= 0 {
		o.LogLines = DefaultLogLines
	}
	if o.Runtime == nil {
		o.Runtime = command.New()
	}
	return o
}
