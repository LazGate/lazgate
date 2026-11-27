// Package hy2web shares the owned LazGate Caddy between provisioning and agents.
package hy2web

import hy2config "laz/internal/common/protocol/hysteria/config"

const (
	ACMEAddress = "127.0.0.1:28263"
	HTTPAddress = "127.0.0.1:28264"
	RootConfig  = "/opt/lazgate/Caddyfile"
)

func Runtime(c hy2config.Config, current map[string]any, domain string, managed bool) (map[string]any, error) {
	runtime, err := c.Runtime(current, domain)
	if err != nil || !managed {
		return runtime, err
	}
	if acme, ok := runtime["acme"].(map[string]any); ok {
		acme["type"] = "http"
		acme["listenHost"] = "127.0.0.1"
		acme["http"] = map[string]any{"altPort": 28263}
	}
	if m, ok := runtime["masquerade"].(map[string]any); ok && c.Masquerade.WebMode == "auto" {
		m["listenHTTP"], m["listenHTTPS"], m["forceHTTPS"] = HTTPAddress, "", false
	}
	return runtime, nil
}
