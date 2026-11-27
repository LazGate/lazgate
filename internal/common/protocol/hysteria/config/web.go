package hy2config

// WebListeners resolves LazGate's web mode into native Hysteria listeners.
func (m Masquerade) WebListeners() (httpAddress, httpsAddress string, forceHTTPS bool) {
	if m.Type == "off" {
		return "", "", false
	}
	switch m.WebMode {
	case "auto":
		return ":80", ":443", true
	case "http3":
		return "", "", false
	case "manual":
		return m.ListenHTTP, m.ListenHTTPS, m.ForceHTTPS
	}
	return "", "", false
}
