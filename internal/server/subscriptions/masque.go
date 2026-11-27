package subscriptions

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"strconv"

	"howett.net/plist"
	masqueconfig "laz/internal/common/protocol/masque/config"
	"laz/internal/server/common/pki"
	"laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

// Masque emits one Apple relay (HTTP/3 with HTTP/2 fallback), never a chain of
// listeners. Additional listener addresses are exported separately for Basic.
func Masque(c model.MasqueNodeConfig, m model.MasqueConnectionMaterial, title string) ([]model.IssuedConfig, error) {
	s, err := masqueconfig.Decode([]byte(c.SettingsJSON))
	if err != nil {
		return nil, err
	}
	if err = masqueconfig.ValidateEndpoint(c.EndpointHost); err != nil {
		return nil, err
	}
	if m.ConnectionID.IsZero() {
		return nil, errors.New("MASQUE connection ID is required")
	}
	var configs []model.IssuedConfig
	if s.AuthMode == masqueconfig.Basic {
		if m.Password == "" {
			return nil, errors.New("MASQUE password is missing")
		}
		for _, l := range s.Listeners {
			body := struct {
				Name      string                 `json:"name"`
				Endpoint  string                 `json:"endpoint"`
				Transport masqueconfig.Transport `json:"transport"`
				Username  string                 `json:"username"`
				Password  string                 `json:"password"`
			}{title, net.JoinHostPort(c.EndpointHost, strconv.Itoa(l.Port)), l.Transport, m.ConnectionID.String(), m.Password}
			raw, err := json.MarshalIndent(body, "", "  ")
			if err != nil {
				return nil, err
			}
			configs = append(configs, model.IssuedConfig{ConnectionID: m.ConnectionID, Kind: model.ConfigMasqueJSON, Slug: "masque-" + string(l.Transport) + "-" + strconv.Itoa(l.Port), Name: title, Client: "masque", ContentType: "application/json", Config: string(raw)})
		}
	}
	if !s.TCP.Enabled || !s.UDP.Enabled {
		return configs, nil
	}
	relay := map[string]any{}
	for _, l := range s.Listeners {
		key := "HTTP3RelayURL"
		if l.Transport == masqueconfig.HTTP2 {
			key = "HTTP2RelayURL"
		}
		if _, exists := relay[key]; !exists {
			relay[key] = "https://" + net.JoinHostPort(c.EndpointHost, strconv.Itoa(l.Port)) + "/.well-known/masque/udp/{target_host}/{target_port}/"
		}
	}
	payloads := []any{}
	if s.AuthMode == masqueconfig.Basic {
		relay["AdditionalHTTPHeaderFields"] = map[string]string{"Proxy-Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(m.ConnectionID.String()+":"+m.Password))}
	} else {
		password, err := token.New()
		if err != nil {
			return nil, err
		}
		identity, err := pki.PKCS12(pki.Identity{CertificatePEM: m.CertificatePEM, PrivateKeyPEM: m.PrivateKeyPEM}, c.ClientCAPEM, password.String())
		if err != nil {
			return nil, err
		}
		certificate := applePayload("com.apple.security.pkcs12", title, m.ConnectionID, "identity")
		certificate["PayloadContent"], certificate["Password"] = identity, password.String()
		relay["PayloadCertificateUUID"] = certificate["PayloadUUID"]
		payloads = append(payloads, certificate)
	}
	network := applePayload("com.apple.relay.managed", title, m.ConnectionID, "relay")
	network["Relays"] = []any{relay}
	// Do not pin the public TLS key: ACME renewal must not invalidate profiles.
	payloads = append(payloads, network)
	profile := applePayload("Configuration", title, m.ConnectionID, "profile")
	profile["PayloadContent"] = payloads
	raw, err := plist.MarshalIndent(profile, plist.XMLFormat, "  ")
	if err != nil {
		return nil, err
	}
	configs = append(configs, model.IssuedConfig{ConnectionID: m.ConnectionID, Kind: model.ConfigAppleRelay, Slug: "apple-relay", Name: title, Client: "apple-relay", ContentType: "application/x-apple-aspen-config", Config: string(raw)})
	return configs, nil
}

func applePayload(kind, title string, id util.UUID, suffix string) map[string]any {
	return map[string]any{"PayloadType": kind, "PayloadVersion": 1, "PayloadUUID": util.New().String(), "PayloadIdentifier": "app.lazgate.relay." + id.String() + "." + suffix, "PayloadDisplayName": title}
}
