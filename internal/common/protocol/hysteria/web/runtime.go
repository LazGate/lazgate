// Package hy2web shares the owned LazGate Caddy between provisioning and agents.
package hy2web

import (
	"net/netip"

	"laz/internal/common/managedweb"
	hy2config "laz/internal/common/protocol/hysteria/config"
)

func Runtime(c hy2config.Config, current map[string]any, domain string, managed bool) (map[string]any, error) {
	runtime, err := c.Runtime(current, domain)
	if err != nil || !managed {
		return runtime, err
	}
	if acme, ok := runtime["acme"].(map[string]any); ok {
		acme["type"] = "http"
		address := netip.MustParseAddrPort(managedweb.HysteriaACMEAddress)
		acme["listenHost"] = address.Addr().String()
		acme["http"] = map[string]any{"altPort": int(address.Port())}
	}
	if m, ok := runtime["masquerade"].(map[string]any); ok && c.Masquerade.WebMode == "auto" {
		m["listenHTTP"], m["listenHTTPS"], m["forceHTTPS"] = managedweb.HTTPAddress, "", false
	}
	return runtime, nil
}
