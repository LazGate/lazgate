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
	params, err := amneziaClientParameters(config, material)
	if err != nil {
		return "", err
	}
	address := params.IPv4 + "/" + strconv.Itoa(nativeawg.DefaultAssignedPrefix)
	if params.IPv6 != "" {
		address += ", " + params.IPv6 + "/128"
	}
	return renderProfile(config, []string{
		"[Interface]",
		"PrivateKey = " + params.PrivateKey,
		"Address = " + address,
		"DNS = " + strings.Join(params.DNS, ", "),
		"MTU = " + strconv.Itoa(params.MTU),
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
		"PublicKey = " + params.PublicKey,
		"PresharedKey = " + params.PresharedKey,
		"Endpoint = " + net.JoinHostPort(params.Host, strconv.Itoa(config.EndpointPort)),
		"AllowedIPs = " + strings.Join(params.AllowedIPs, ", "),
		"PersistentKeepalive = " + strconv.Itoa(config.PersistentKeepalive),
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
		}
		if line == "[Interface]" {
			if config.ContentPaddingAddition != "" {
				out = append(out, "ContentPaddingAddition = "+config.ContentPaddingAddition)
			}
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

func NewAmneziaExport(connectionID util.UUID, name string, conf string) model.ConfigExport {
	return model.ConfigExport{
		ConnectionID: connectionID,
		Kind:         model.ConfigAmneziaConf,
		Slug:         "awg-conf",
		Name:         nativeawg.DefaultString(name, "AmneziaWG .conf"),
		Client:       "amneziawg",
		ContentType:  "text/plain; charset=utf-8",
		Config:       conf,
	}
}
