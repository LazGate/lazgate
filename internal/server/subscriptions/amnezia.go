package subscriptions

import (
	"encoding/json"
	"net"
	"strconv"
	"strings"

	awgconfig "laz/internal/common/protocol/amnezia/config"
	"laz/internal/common/util"
	nativeawg "laz/internal/server/agent/amnezia/config"
	"laz/internal/server/common/model"
)

func RenderClientConf(config model.AmneziaWGNodeConfig, material model.AmneziaWGConnectionMaterial) (string, error) {
	if err := nativeawg.ValidateNodeConfig(config); err != nil {
		return "", err
	}
	clientPrivateKey, err := nativeawg.ValidateConfigValue("client private key", material.ClientPrivateKey)
	if err != nil {
		return "", err
	}
	psk, err := nativeawg.ValidateConfigValue("preshared key", material.PresharedKey)
	if err != nil {
		return "", err
	}
	serverPublicKey, err := nativeawg.ValidateConfigValue("server public key", config.ServerPublicKey)
	if err != nil {
		return "", err
	}
	endpointHost, err := nativeawg.ValidateEndpointHost(config.EndpointHost)
	if err != nil {
		return "", err
	}
	if err := nativeawg.ValidatePort("endpoint port", config.EndpointPort); err != nil {
		return "", err
	}
	assignedIPv4, err := nativeawg.ValidateIPv4Address("assigned IPv4", material.AssignedIPv4)
	if err != nil {
		return "", err
	}
	dns, err := nativeawg.ValidateDNS(nativeawg.DefaultString(config.DNS, nativeawg.DefaultDNS))
	if err != nil {
		return "", err
	}
	mtu := nativeawg.DefaultInt(config.MTU, nativeawg.DefaultMTU)
	keepalive := config.PersistentKeepalive
	allowedIPs, err := nativeawg.ValidateAllowedRoutes(nativeawg.DefaultString(config.ClientRouteAllowedIPs, nativeawg.DefaultClientRouteAllowedIPs))
	if err != nil {
		return "", err
	}

	address := assignedIPv4 + "/" + strconv.Itoa(nativeawg.DefaultAssignedPrefix)
	if config.OutgoingIPv6 {
		ip, err := awgconfig.TunnelIPv6(config.NodeID, assignedIPv4)
		if err != nil {
			return "", err
		}
		address += ", " + ip.String() + "/128"
	}
	return renderProfile(config, []string{
		"[Interface]",
		"PrivateKey = " + clientPrivateKey,
		"Address = " + address,
		"DNS = " + dns,
		"MTU = " + strconv.Itoa(mtu),
		"Jc = " + strconv.Itoa(config.JC),
		"Jmin = " + strconv.Itoa(config.JMin),
		"Jmax = " + strconv.Itoa(config.JMax),
		"S1 = " + strconv.Itoa(config.S1),
		"S2 = " + strconv.Itoa(config.S2),
		"S3 = " + strconv.Itoa(config.S3),
		"S4 = " + strconv.Itoa(config.S4),
		"H1 = " + config.H1,
		"H2 = " + config.H2,
		"H3 = " + config.H3,
		"H4 = " + config.H4,
		"I1 = " + config.I1,
		"I2 = " + config.I2,
		"I3 = " + config.I3,
		"I4 = " + config.I4,
		"I5 = " + config.I5,
		"",
		"[Peer]",
		"PublicKey = " + serverPublicKey,
		"PresharedKey = " + psk,
		"Endpoint = " + net.JoinHostPort(endpointHost, strconv.Itoa(config.EndpointPort)),
		"AllowedIPs = " + allowedIPs,
		"PersistentKeepalive = " + strconv.Itoa(keepalive),
		"",
	}), nil
}

func renderProfile(config model.AmneziaWGNodeConfig, lines []string) string {
	out := make([]string, 0, len(lines)+1)
	for _, line := range lines {
		if strings.HasPrefix(line, "I") && strings.HasSuffix(line, " = ") {
			continue
		}
		out = append(out, line)
		if line == "[Interface]" && config.HeaderProtectionKey != "" {
			out = append(out, "HeaderProtectionKey = "+config.HeaderProtectionKey)
			if config.ContentPaddingAddition != "" {
				out = append(out, "ContentPaddingAddition = "+config.ContentPaddingAddition)
			}
		}
		if line == "[Interface]" {
			var timings map[string]string
			_ = json.Unmarshal([]byte(config.TimingsJSON), &timings)
			for _, key := range awgconfig.Timings {
				if timings[key] != "" {
					out = append(out, key+" = "+timings[key])
				}
			}
			out = append(out, "RandomTrailers = "+awgconfig.FormatBool(config.RandomTrailers), "DisableCookies = "+awgconfig.FormatBool(config.DisableCookies))
		}
	}
	return strings.Join(out, "\n")
}

func NewIssuedAmneziaConf(connectionID util.UUID, name string, conf string) model.IssuedConfig {
	return model.IssuedConfig{
		ConnectionID: connectionID,
		Kind:         model.ConfigAmneziaConf,
		Slug:         "awg-conf",
		Name:         nativeawg.DefaultString(name, "AmneziaWG .conf"),
		Client:       "amneziawg",
		ContentType:  "text/plain; charset=utf-8",
		Config:       conf,
	}
}
