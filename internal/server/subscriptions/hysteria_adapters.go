package subscriptions

import (
	"encoding/base64"
	"laz/internal/common/domainname"
	"net/url"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

// Adapters own serialization, client metadata and import schemes. The exporter
// owns authorization, credentials, profile selection and stable token URLs.
type hysteriaAdapter interface {
	deliveryAdapter
	Compatible(bool, string) error
	Build(*Export, model.Hysteria2NodeConfig, util.UUID, string, model.ClientProfile) error
}

type uriAdapter struct{ client string }

func hysteriaSingBoxOutbound(c model.Hysteria2NodeConfig, id util.UUID, password string) (singBoxOutbound, error) {
	host, hostErr := domainname.Host(c.EndpointHost)
	if hostErr != nil || c.EndpointPort < 1 || c.EndpointPort > 65535 {
		return singBoxOutbound{}, CompatibilityError("Invalid Hysteria endpoint")
	}
	vpn := singBoxOutbound{Type: "hysteria2", Tag: "vpn", Server: host, ServerPort: c.EndpointPort, Password: id.String() + ":" + password, TLS: &singBoxTLS{true, host}}
	if c.ObfsEnabled {
		vpn.Obfs = &singBoxObfs{c.ObfsType, c.ObfsPassword}
	}
	return vpn, nil
}

func (a uriAdapter) Build(out *Export, config model.Hysteria2NodeConfig, id util.UUID, password string, p model.ClientProfile) error {
	if a.client == "happ" {
		meta, err := HappProfileMeta(p)
		if err != nil {
			return err
		}
		out.ProfileMeta = meta
	}
	var err error
	out.Body, err = URI(config, id, password, out.Name)
	return err
}
func (a uriAdapter) ImportURL(subscription string) string {
	switch a.client {
	case "happ":
		return "happ://add/" + subscription
	case "hiddify":
		return "hiddify://import/" + subscription
	case "v2box":
		return (&url.URL{Scheme: "v2box", Host: "install-sub", RawQuery: url.Values{"url": {subscription}}.Encode()}).String()
	}
	return ""
}
func (a uriAdapter) Headers(out Export) map[string]string {
	h := map[string]string{}
	switch a.client {
	case "happ":
		h["routing"] = out.ProfileMeta.Routing
		h["profile-title"] = out.ProfileMeta.Title
		h["announce"] = "base64:" + base64.StdEncoding.EncodeToString([]byte(out.ProfileMeta.Announce))
	case "hiddify", "v2box":
		h["profile-title"] = "base64:" + base64.StdEncoding.EncodeToString([]byte(out.Name))
		if a.client == "v2box" && out.Notice != "" {
			h["announce"] = "base64:" + base64.StdEncoding.EncodeToString([]byte(out.Notice))
		}
	}
	return h
}

func (a uriAdapter) Compatible(enabled bool, obfs string) error {
	if !enabled {
		return nil
	}
	if obfs == "salamander" {
		if a.client == "v2box" {
			return CompatibilityError("Salamander compatibility with V2Box is unverified; use another client")
		}
		return nil
	}
	if obfs == "gecko" {
		if a.client == "hysteria" {
			return nil
		}
		if a.client == "happ" {
			return CompatibilityError("Gecko compatibility with Happ is unverified; use Hysteria URI")
		}
		return CompatibilityError("Gecko is not supported by this client adapter; use Hysteria URI")
	}
	return CompatibilityError("unsupported Hysteria obfuscation")
}
