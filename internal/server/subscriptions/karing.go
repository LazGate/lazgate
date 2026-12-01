package subscriptions

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

type karingAdapter struct{ subscriptionAdapter }

func (karingAdapter) Compatible(enabled bool, obfs string) error {
	return (singBoxAdapter{}).Compatible(enabled, obfs)
}
func (karingAdapter) Build(out *Export, c model.Hysteria2NodeConfig, id util.UUID, password string, p model.ClientProfile) error {
	vpn, err := hysteriaSingBoxOutbound(c, id, password)
	if err != nil {
		return err
	}
	return renderKaring(out, vpn, p)
}

func (karingAdapter) BuildAmnezia(out *Export, c model.AmneziaWGNodeConfig, m model.AmneziaWGConnectionMaterial, p model.ClientProfile) error {
	params, err := amneziaClientParameters(c, m)
	if err != nil {
		return err
	}
	awg := map[string]any{"version": 3, "jc": c.JC, "jmin": c.JMin, "jmax": c.JMax, "s1": c.S1, "s2": c.S2, "s3": c.S3, "s4": c.S4, "h1": c.H1, "h2": c.H2, "h3": c.H3, "h4": c.H4, "random_trailers": c.RandomTrailers, "disable_cookies": c.DisableCookies}
	for i, v := range []string{c.I1, c.I2, c.I3, c.I4, c.I5} {
		if v != "" {
			awg["i"+strconv.Itoa(i+1)] = v
		}
	}
	if c.HeaderProtectionKey != "" {
		awg["header_protection_key"] = c.HeaderProtectionKey
	}
	for k, v := range params.Extras {
		if v != "" {
			awg[strings.ReplaceAll(mihomoExtraNames[k], "-", "_")] = v
		}
	}
	addresses := []string{params.IPv4 + "/32"}
	if params.IPv6 != "" {
		addresses = append(addresses, params.IPv6+"/128")
	}
	// Karing imports legacy outbounds, then moves WG to endpoints. Peers must
	// already use endpoint address/port, rather than legacy server/server_port.
	vpn := map[string]any{"type": "wireguard", "tag": "vpn", "server": params.Host, "server_port": c.EndpointPort, "local_address": addresses, "private_key": params.PrivateKey, "peer_public_key": params.PublicKey, "pre_shared_key": params.PresharedKey, "mtu": params.MTU, "amnezia": awg, "peers": []any{map[string]any{"address": params.Host, "port": c.EndpointPort, "public_key": params.PublicKey, "pre_shared_key": params.PresharedKey, "allowed_ips": params.AllowedIPs, "persistent_keepalive_interval": c.PersistentKeepalive}}}
	return renderKaring(out, vpn, p)
}

type karingRemoteSet struct {
	Type           string `json:"type"`
	Tag            string `json:"tag"`
	Format         string `json:"format"`
	URL            string `json:"url"`
	DownloadDetour string `json:"download_detour"`
}
type karingRoute struct {
	RuleSet  string `json:"rule_set"`
	Outbound string `json:"outbound"`
}
type karingConfig struct {
	Outbounds []any `json:"outbounds"`
	Route     struct {
		Rules   []karingRoute     `json:"rules"`
		RuleSet []karingRemoteSet `json:"rule_set"`
		Final   string            `json:"final"`
	} `json:"route"`
}
type karingRuleSet struct {
	Version int                   `json:"version"`
	Rules   []map[string][]string `json:"rules"`
}
type karingRuleGroup struct {
	action model.RouteAction
	source karingRuleSet
}

func karingGroups(p model.ClientProfile) ([]karingRuleGroup, string, error) {
	normalized, normalizeErr := p.Config.Normalized()
	if normalizeErr != nil {
		return nil, "", CompatibilityError("Invalid routing profile")
	}
	p.Config = normalized
	b, err := json.Marshal(p.Config)
	if err != nil {
		return nil, "", err
	}
	rev := fmt.Sprintf("%x", sha256.Sum256(b))
	groups := []karingRuleGroup{}
	add := func(action model.RouteAction, rule map[string][]string) {
		// Only adjacent identical actions may share a set; each source rule is an OR
		// alternative. Never merge across another action or combine match types (AND).
		if len(groups) == 0 || groups[len(groups)-1].action != action {
			groups = append(groups, karingRuleGroup{action, karingRuleSet{Version: 3}})
		}
		g := &groups[len(groups)-1]
		g.source.Rules = append(g.source.Rules, rule)
	}
	for _, r := range p.Config.Rules {
		key, value := string(r.Match), r.Value
		switch r.Match {
		case model.MatchIP:
			ip, _ := netip.ParseAddr(value)
			value = netip.PrefixFrom(ip, ip.BitLen()).String()
			key = "ip_cidr"
		case model.MatchCIDR:
			key = "ip_cidr"
		}
		add(r.Action, map[string][]string{key: {value}})
	}
	add(p.Config.Default, map[string][]string{"ip_cidr": {"0.0.0.0/0", "::/0"}})
	return groups, rev, nil
}
func renderKaring(out *Export, vpn any, p model.ClientProfile) error {
	groups, rev, err := karingGroups(p)
	if err != nil {
		return err
	}
	c := karingConfig{Outbounds: []any{vpn, map[string]string{"type": "direct", "tag": "direct"}, map[string]string{"type": "block", "tag": "block"}}}
	c.Route.Final = string(p.Config.Default)
	for i, g := range groups {
		tag := fmt.Sprintf("lazgate-%s-%06d", rev, i)
		q := url.Values{"client": {"karing"}, "representation": {"karing-rules"}, "profile": {hex.EncodeToString([]byte(p.Slug))}, "revision": {rev}, "index": {strconv.Itoa(i)}}
		c.Route.RuleSet = append(c.Route.RuleSet, karingRemoteSet{"remote", tag, "source", "?" + q.Encode(), "direct"})
		c.Route.Rules = append(c.Route.Rules, karingRoute{tag, string(g.action)})
	}
	out.ProfileMeta = ProfileMeta{Title: p.Name, Announce: p.Description, Found: true}
	return out.setDocument(c, "application/json")
}

// BindSubscriptionURL finalizes remote resources for portal, download and HTTP
// subscription alike. Karing lowercases rule-set URLs, so use hex for token and
// slug only on the rule endpoint; the existing subscription token stays intact.
func (e *Export) BindSubscriptionURL(subscription string) error {
	if e.Client != "karing" {
		return nil
	}
	u, err := url.Parse(subscription)
	if err != nil {
		return err
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("invalid subscription URL")
	}
	prefix := "/export/"
	if strings.Contains(u.Path, "/export-group/") {
		prefix = "/export-group/"
	}
	offset := strings.LastIndex(u.Path, prefix)
	if offset < 0 {
		return fmt.Errorf("invalid subscription path")
	}
	token, err := accesstoken.Parse(u.Path[offset+len(prefix):])
	if err != nil {
		return err
	}
	u.Path = u.Path[:offset] + prefix + hex.EncodeToString(token.Bytes())
	u.RawPath = ""
	u.Fragment = ""
	c, prepared := e.document.(karingConfig)
	if !prepared {
		if err = json.Unmarshal([]byte(e.Body), &c); err != nil {
			return err
		}
	}
	basePath := u.Path
	for i := range c.Route.RuleSet {
		u.Path = basePath + fmt.Sprintf("/lazgate-%s-%06d.json", c.Route.Rules[i].Outbound, i)
		rel, err := url.Parse(c.Route.RuleSet[i].URL)
		if err != nil {
			return err
		}
		query := rel.Query()
		if prefix == "/export-group/" {
			query.Set("protocol", u.Query().Get("protocol"))
		}
		u.RawQuery = query.Encode()
		c.Route.RuleSet[i].URL = u.String()
	}
	return e.setDocument(c, "application/json")
}

// KaringRuleSet loads no VPN materials. Authorization uses the same revocable
// subscription token as the main config, with active connection/user/profile.
func (s *Exporter) KaringRuleSet(userID, connectionID util.UUID, slug, revision string, index int) ([]byte, error) {
	c, _, err := s.context(userID, connectionID)
	if err != nil {
		return nil, err
	}
	if c.Protocol != model.ProtocolHysteria2 && c.Protocol != model.ProtocolAmneziaWG {
		return nil, CompatibilityError("unsupported protocol")
	}
	p, err := s.store.GetClientProfile("karing", slug)
	if err != nil {
		return nil, err
	}
	if p.Client != "karing" || p.Status != model.StatusActive {
		return nil, CompatibilityError("routing profile is unavailable for this representation")
	}
	groups, rev, err := karingGroups(p)
	if err != nil {
		return nil, err
	}
	if revision != rev || index < 0 || index >= len(groups) {
		return nil, CompatibilityError("routing rules changed; refresh the subscription")
	}
	return json.Marshal(groups[index].source)
}
