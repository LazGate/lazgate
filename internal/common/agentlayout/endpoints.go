package agentlayout

import (
	"net"
	"net/url"
)

// GRPCTargetFromURL is the fallback used by the agent when the control
// plane has not configured a separate gRPC target.
func GRPCTargetFromURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return raw
	}
	if u.Port() != "" {
		return u.Host
	}
	return net.JoinHostPort(u.Hostname(), "9443")
}
