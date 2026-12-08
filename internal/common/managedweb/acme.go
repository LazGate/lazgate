package managedweb

import (
	"errors"
	"laz/internal/common/domainname"
	"laz/internal/common/util"
	"strings"
)

type RouteOwner string

const (
	HysteriaRoute RouteOwner = "hysteria"
	MasqueRoute   RouteOwner = "masque"
)

// ACMEAddress returns the local HTTP-01 listener for a supported route owner.
func (owner RouteOwner) ACMEAddress() string {
	switch owner {
	case HysteriaRoute:
		return HysteriaACMEAddress
	case MasqueRoute:
		return MasqueACMEAddress
	default:
		return ""
	}
}

// ACMERoute serves only HTTP-01, leaving TLS and VPN ports to the VPN service.
func ACMERoute(owner RouteOwner, domain string) (string, error) {
	address := owner.ACMEAddress()
	if address == "" {
		return "", errors.New("invalid ACME route owner")
	}
	name, nameErr := domainname.Domain(domain)
	if nameErr != nil {
		return "", errors.New("invalid ACME domain")
	}
	domain = name
	if !util.PublicDomain(domain) {
		return "", errors.New("invalid ACME domain")
	}
	domain = strings.ToLower(domain)
	return common + routeOwnership + strings.ReplaceAll(strings.TrimPrefix(routeStart, common+routeOwnership), "hysteria", string(owner)) + `
if [ -f "$sites/lazgate.caddy" ]; then
 panel=$(panel_domain "$sites/lazgate.caddy") || fail 'Unknown panel fragment'
 [ "$panel" != '` + domain + `' ] || fail 'VPN domain conflicts with panel domain'
fi
route_domain_available ` + "'" + domain + "'" + ` "$sites/` + string(owner) + `.caddy"
cat >"$tx/next" <<'LAZGATE_ACME'
# LazGate route owner: ` + string(owner) + `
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
mv -f "$tx/next" "$sites/` + string(owner) + `.caddy"
validate && reload
`, nil
}
