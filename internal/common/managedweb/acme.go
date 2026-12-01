package managedweb

import (
	"errors"
	"laz/internal/common/domainname"
	"laz/internal/common/util"
	"net/netip"
	"strings"
)

// ACMERoute serves only HTTP-01, leaving TLS and VPN ports to the VPN service.
func ACMERoute(domain, address string) (string, error) {
	name, nameErr := domainname.Domain(domain)
	if nameErr != nil {
		return "", errors.New("invalid ACME domain")
	}
	domain = name
	a, err := netip.ParseAddrPort(address)
	if !util.PublicDomain(domain) || err != nil || !a.Addr().IsLoopback() || a.Port() == 0 {
		return "", errors.New("invalid ACME domain or local listener")
	}
	domain = strings.ToLower(domain)
	return common + strings.ReplaceAll(strings.TrimPrefix(routeStart, common), "hysteria.caddy", "masque.caddy") + `
if [ -f "$sites/lazgate.caddy" ]; then
 panel=$(panel_domain "$sites/lazgate.caddy") || fail 'Unknown panel fragment'
 [ "$panel" != '` + domain + `' ] || fail 'VPN domain conflicts with panel domain'
fi
cat >"$tx/next" <<'LAZGATE_ACME'
http://` + domain + ` {
 handle /.well-known/acme-challenge/* {
  reverse_proxy ` + address + `
 }
 handle {
  respond 404
 }
}
LAZGATE_ACME
chmod 644 "$tx/next"
mv -f "$tx/next" "$sites/masque.caddy"
validate && reload
`, nil
}
