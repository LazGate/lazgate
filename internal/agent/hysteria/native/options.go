package native

import (
	"context"
	"os/exec"
	"strings"
)

// Options configures native commands and their execution dependencies.
type Options struct {
	BaseURL                 string
	Secret                  string
	ConfigPath, ServiceName string
	LogLines                int
	Run                     func(context.Context, string, ...string) ([]byte, error)
	WebPresent              func() (bool, error)
}

const DefaultLogLines = 80

func (o Options) normalized() Options {
	o.BaseURL = strings.TrimRight(o.BaseURL, "/")
	if o.LogLines <= 0 {
		o.LogLines = DefaultLogLines
	}
	if o.Run == nil {
		o.Run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return exec.CommandContext(ctx, name, args...).CombinedOutput()
		}
	}
	if o.WebPresent == nil {
		o.WebPresent = managedWebPresent
	}
	return o
}
