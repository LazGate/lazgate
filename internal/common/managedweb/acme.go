package managedweb

import (
	"errors"
	"laz/internal/common/domainname"
	"laz/internal/common/util"
	"net/netip"
	"strings"
)

type RouteOwner string

const (
	ShoesRoute    RouteOwner = "shoes"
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
check_panel_domain '` + domain + `'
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

// ShoesRouteScript uses the preflight-selected loopback port for both
// HTTP-01 and the optional website. Caddy preserves the original Host.
func ShoesRouteScript(domain, backend string, website bool) (string, error) {
	addr, err := netip.ParseAddrPort(backend)
	if err != nil || !addr.Addr().IsLoopback() || addr.Port() == 0 || addr.Addr().Zone() != "" || !util.PublicDomain(domain) {
		return "", errors.New("invalid Shoes route")
	}
	domain = strings.ToLower(domain)
	start := common + routeOwnership + strings.ReplaceAll(strings.TrimPrefix(routeStart, common+routeOwnership), "hysteria", "shoes")
	body := "respond 404"
	https := ""
	if website {
		body = "redir https://" + domain + "{uri} permanent"
		https = "https://" + domain + " {\n  reverse_proxy " + addr.String() + "\n}\n"
	}
	return start + `
check_panel_domain '` + domain + `'
route_domain_available '` + domain + `' "$sites/shoes.caddy"
cat >"$tx/next" <<'LAZGATE_SHOES'
# LazGate route owner: shoes
http://` + domain + ` {
  handle /.well-known/acme-challenge/* {
    reverse_proxy ` + addr.String() + `
  }
  handle {
    ` + body + `
  }
}
` + https + `LAZGATE_SHOES
chmod 644 "$tx/next"
mv -f "$tx/next" "$sites/shoes.caddy"
validate && reload
`, nil
}
