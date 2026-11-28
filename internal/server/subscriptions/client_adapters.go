package subscriptions

import (
	"encoding/base64"
	"encoding/json"
	"net/netip"
	"net/url"
	"strings"

	awgconfig "laz/internal/common/protocol/amnezia/config"
	nativeawg "laz/internal/server/agent/amnezia/config"
	"laz/internal/server/common/model"
)

// Delivery is independent of the VPN protocol. Adapters never own tokens or
// identities; a single client/profile can serialize either connection type.
type deliveryAdapter interface {
	ImportURL(string) string
	Headers(Export) map[string]string
}
type amneziaAdapter interface {
	BuildAmnezia(*Export, model.AmneziaWGNodeConfig, model.AmneziaWGConnectionMaterial, model.ClientProfile) error
}
type subscriptionAdapter struct{ scheme string }

func (a subscriptionAdapter) ImportURL(subscription string) string {
	return a.NamedImportURL(subscription, "")
}
func (a subscriptionAdapter) NamedImportURL(subscription, name string) string {
	q := url.Values{"url": {subscription}}
	if name != "" {
		q.Set("name", name)
	}
	if a.scheme == "clashmi" {
		q.Set("overwrite", "false")
	}
	return (&url.URL{Scheme: a.scheme, Host: "install-config", RawQuery: q.Encode()}).String()
}
func (subscriptionAdapter) Headers(out Export) map[string]string {
	h := map[string]string{}
	h["profile-title"] = "base64:" + base64.StdEncoding.EncodeToString([]byte(out.Name))
	return h
}

// This projection is also used by catalog discovery; no access keys are needed.
func amneziaCompatibility(client string, c model.AmneziaRepresentationSettings) error {
	if client != "clash-mi" && client != "karing" && client != "hiddify" {
		return nil
	}
	extras, err := amneziaExtras(c.ContentPaddingAddition, c.TimingsJSON)
	if err != nil {
		return err
	}
	for _, field := range append([]string{"ContentPaddingAddition"}, awgconfig.Timings...) {
		// Neither pinned AWG device accepts the native '(off)' sentinel. Zero or an
		// absent timing selects the built-in timeout, NOT a disabled timeout.
		if extras[field] == "(off)" {
			return CompatibilityError(field + " = (off) cannot be preserved by this client; use AmneziaWG native")
		}
	}
	if client == "clash-mi" || client == "karing" || client == "hiddify" {
		allowed := splitConfigList(nativeawg.DefaultString(c.AllowedIPs, nativeawg.DefaultClientRouteAllowedIPs))
		for _, s := range splitConfigList(nativeawg.DefaultString(c.DNS, nativeawg.DefaultDNS)) {
			ip, e := netip.ParseAddr(s)
			if e != nil || !allowedDestination(allowed, ip) || (ip.Is6() && !c.OutgoingIPv6) {
				return CompatibilityError("AWG DNS must be an IP address reachable through the saved AllowedIPs; use AmneziaWG native")
			}
			if client == "hiddify" && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || !ip.IsGlobalUnicast()) {
				return CompatibilityError("Hiddify 5.9.15 does not import private AWG DNS; use AmneziaWG native or Clash Mi")
			}
			if client == "karing" && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || !ip.IsGlobalUnicast()) {
				return CompatibilityError("Karing 1.2.26.2920 does not import private AWG DNS from routed subscriptions; use AmneziaWG native or Clash Mi")
			}
		}
	}
	return nil
}
func amneziaSettings(c model.AmneziaWGNodeConfig) model.AmneziaRepresentationSettings {
	return model.AmneziaRepresentationSettings{ContentPaddingAddition: c.ContentPaddingAddition, TimingsJSON: c.TimingsJSON, DNS: c.DNS, AllowedIPs: c.ClientRouteAllowedIPs, OutgoingIPv6: c.OutgoingIPv6, PersistentKeepalive: c.PersistentKeepalive}
}
func amneziaExtras(padding, timings string) (map[string]string, error) {
	extras := map[string]string{}
	if timings != "" {
		if err := json.Unmarshal([]byte(timings), &extras); err != nil {
			return nil, CompatibilityError("Invalid AWG timing settings")
		}
	}
	if extras == nil {
		extras = map[string]string{}
	}
	extras["ContentPaddingAddition"] = padding
	return extras, nil
}

type awgClientParameters struct {
	Host, IPv4, IPv6                    string
	PrivateKey, PublicKey, PresharedKey string
	MTU                                 int
	AllowedIPs, DNS                     []string
	Extras                              map[string]string
}

func amneziaClientParameters(c model.AmneziaWGNodeConfig, m model.AmneziaWGConnectionMaterial) (awgClientParameters, error) {
	var p awgClientParameters
	if err := nativeawg.ValidateNodeConfig(c); err != nil {
		return p, err
	}
	var err error
	p.Host, err = nativeawg.ValidateEndpointHost(c.EndpointHost)
	if err != nil {
		return p, err
	}
	p.IPv4, err = nativeawg.ValidateIPv4Address("assigned IPv4", m.AssignedIPv4)
	if err != nil {
		return p, err
	}
	p.PrivateKey, err = nativeawg.ValidateConfigValue("client private key", m.ClientPrivateKey)
	if err != nil {
		return p, err
	}
	p.PublicKey, err = nativeawg.ValidateConfigValue("server public key", c.ServerPublicKey)
	if err != nil {
		return p, err
	}
	p.PresharedKey, err = nativeawg.ValidateConfigValue("preshared key", m.PresharedKey)
	if err != nil {
		return p, err
	}
	if c.OutgoingIPv6 {
		ip, e := awgconfig.TunnelIPv6(c.NodeID, p.IPv4)
		if e != nil {
			return p, e
		}
		p.IPv6 = ip.String()
	}
	p.MTU = nativeawg.DefaultInt(c.MTU, nativeawg.DefaultMTU)
	p.DNS = splitConfigList(nativeawg.DefaultString(c.DNS, nativeawg.DefaultDNS))
	p.AllowedIPs = splitConfigList(nativeawg.DefaultString(c.ClientRouteAllowedIPs, nativeawg.DefaultClientRouteAllowedIPs))
	p.Extras, err = amneziaExtras(c.ContentPaddingAddition, c.TimingsJSON)
	return p, err
}
func splitConfigList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
}
func allowedDestination(routes []string, ip netip.Addr) bool {
	for _, s := range routes {
		p, e := netip.ParsePrefix(s)
		if e == nil && p.Contains(ip) {
			return true
		}
	}
	return false
}
func (p awgClientParameters) allows(ip netip.Addr) bool { return allowedDestination(p.AllowedIPs, ip) }

// SubscriptionQuery keeps delivery hints alongside the adapter contract. The
// hint is consumed by Clash Mi during ordinary URL import; the server ignores it.
func (e Export) SubscriptionQuery(profile string) url.Values {
	q := url.Values{"client": {e.Client}, "representation": {e.ID}}
	if e.Routing {
		q.Set("profile", profile)
	}
	if e.Client == "clash-mi" {
		q.Set("overwrite", "false")
	}
	return q
}

var clientAdapters = map[string]deliveryAdapter{
	"hy2-uri":              uriAdapter{"hysteria"},
	"happ-subscription":    uriAdapter{"happ"},
	"hiddify-subscription": uriAdapter{"hiddify"},
	"hiddify-awg":          hiddifyAWGAdapter{uriAdapter{"hiddify"}},
	"v2box-subscription":   uriAdapter{"v2box"},
	"sing-box-config":      singBoxAdapter{},
	"v2box-config":         v2boxJSONAdapter{},
	"clash-mi-config":      mihomoAdapter{subscriptionAdapter{"clashmi"}},
	"karing-config":        karingAdapter{subscriptionAdapter{"karing"}},
}

func (e Export) SubscriptionImportURL(subscription string) string {
	if a, ok := clientAdapters[e.ID].(interface{ NamedImportURL(string, string) string }); ok && e.Subscription {
		return a.NamedImportURL(subscription, e.Name)
	}
	if a := clientAdapters[e.ID]; a != nil && e.Subscription {
		return a.ImportURL(subscription)
	}
	return ""
}
func (e Export) Headers() map[string]string {
	if a := clientAdapters[e.ID]; a != nil {
		return a.Headers(e)
	}
	return map[string]string{}
}
func (e Export) FileExtension() string {
	switch e.Kind {
	case model.ConfigSingBoxJSON, model.ConfigMasqueJSON, model.ConfigXrayJSON:
		return "json"
	case model.ConfigMihomoYAML:
		return "yaml"
	case model.ConfigAppleRelay:
		return "mobileconfig"
	case model.ConfigHy2URI:
		return "txt"
	default:
		return "conf"
	}
}
