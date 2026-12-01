package netpolicy

// InternalNetworks is the common destination policy for private, loopback,
// link-local (including cloud metadata), CGNAT and unspecified addresses.
// Do not include the entire IPv4-mapped IPv6 range: it also represents public
// IPv4 destinations and some consumers match it against every IPv4 address.
func InternalNetworks() []string {
	return []string{"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.168.0.0/16", "::/128", "::1/128", "fc00::/7", "fe80::/10"}
}
