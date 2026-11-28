package subscriptions

import (
	"encoding/base64"
	"encoding/hex"
	"strconv"
	"strings"

	"laz/internal/server/common/model"
)

// Hiddify 5.9.15 imports endpoints, but rebuilds DNS and routing itself.
// Keep this separate from the existing HY2 URI subscription contract.
type hiddifyAWGAdapter struct{ uriAdapter }

func hiddifyAWGRepresentation() Representation {
	return Representation{ID: "hiddify-awg", Client: "hiddify", Name: "Hiddify", Kind: model.ConfigSingBoxJSON, Subscription: true, QR: true, Download: true, ImportScheme: "hiddify", Notice: "Use Hiddify 5.9.15 or later with AmneziaWG support. The subscription keeps your connection settings up to date. Configure DNS and routing in Hiddify: routing profiles from this page are not imported. The server’s address and IPv6 restrictions still apply."}
}

func (hiddifyAWGAdapter) BuildAmnezia(out *Export, c model.AmneziaWGNodeConfig, m model.AmneziaWGConnectionMaterial, _ model.ClientProfile) error {
	if err := amneziaCompatibility("hiddify", amneziaSettings(c)); err != nil {
		return err
	}
	p, err := amneziaClientParameters(c, m)
	if err != nil {
		return err
	}
	awg := map[string]any{"jc": c.JC, "jmin": c.JMin, "jmax": c.JMax, "s1": c.S1, "s2": c.S2, "s3": c.S3, "s4": c.S4, "h1": c.H1, "h2": c.H2, "h3": c.H3, "h4": c.H4, "random_trailers": c.RandomTrailers, "disable_cookies": c.DisableCookies}
	for i, value := range []string{c.I1, c.I2, c.I3, c.I4, c.I5} {
		awg["i"+strconv.Itoa(i+1)] = value
	}
	if c.HeaderProtectionKey != "" {
		key, err := base64.StdEncoding.DecodeString(c.HeaderProtectionKey)
		if err != nil || len(key) != 32 {
			return CompatibilityError("Invalid AWG HeaderProtectionKey")
		}
		awg["header_protection_key"] = hex.EncodeToString(key)
	}
	for key, value := range p.Extras {
		if value != "" {
			awg[strings.ReplaceAll(mihomoExtraNames[key], "-", "_")] = value
		}
	}
	addresses := []string{p.IPv4 + "/32"}
	if p.IPv6 != "" {
		addresses = append(addresses, p.IPv6+"/128")
	}
	endpoint := map[string]any{"type": "awg", "tag": out.Name, "address": addresses, "private_key": p.PrivateKey, "mtu": p.MTU,
		// The fork otherwise enables MTU discovery and may replace the saved MTU.
		"mtu_discovery": false, "awg": awg, "peers": []any{map[string]any{"address": p.Host, "port": c.EndpointPort, "public_key": p.PublicKey, "preshared_key": p.PresharedKey, "allowed_ips": p.AllowedIPs, "persistent_keepalive_interval": c.PersistentKeepalive}}}
	return out.setDocument(map[string]any{"endpoints": []any{endpoint}}, "application/json")
}
