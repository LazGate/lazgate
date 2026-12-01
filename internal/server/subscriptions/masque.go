package subscriptions

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"laz/internal/common/domainname"
	"net"
	"strconv"

	"howett.net/plist"
	masqueconfig "laz/internal/common/protocol/masque/config"
	"laz/internal/server/common/pki"
	"laz/internal/server/common/routing"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func MasqueRepresentation(c model.MasqueNodeConfig, m model.MasqueConnectionMaterial, title string, data model.AppleRepresentationData, representation string, profile model.ClientProfile) ([]model.ConfigExport, error) {
	s, err := masqueconfig.Decode([]byte(c.SettingsJSON))
	if err != nil {
		return nil, err
	}
	c.EndpointHost, err = domainname.Domain(c.EndpointHost)
	if err != nil {
		return nil, err
	}
	if err = masqueconfig.ValidateEndpoint(c.EndpointHost); err != nil {
		return nil, err
	}
	if m.ConnectionID.IsZero() {
		return nil, errors.New("MASQUE connection ID is required")
	}
	if s.AuthMode == masqueconfig.Basic && m.Password == "" {
		return nil, CompatibilityError("MASQUE credentials are missing")
	}
	var configs []model.ConfigExport
	if s.AuthMode == masqueconfig.Basic && representation != "apple-relay" {
		for _, l := range s.Listeners {
			if representation != "masque-"+string(l.Transport)+"-"+strconv.Itoa(l.Port) {
				continue
			}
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
			configs = append(configs, model.ConfigExport{ConnectionID: m.ConnectionID, Kind: model.ConfigMasqueJSON, Slug: "masque-" + string(l.Transport) + "-" + strconv.Itoa(l.Port), Name: title, Client: "masque", ContentType: "application/json", Config: string(raw)})
		}
	}
	if !s.TCP.Enabled || !s.UDP.Enabled || representation != "apple-relay" {
		return configs, nil
	}
	var domains routing.AppleDomains
	payloadID := m.ConnectionID
	if !profile.ID.IsZero() {
		domains, err = routing.AppleRelay(profile.Config)
		if err != nil {
			return nil, CompatibilityError(err.Error())
		}
		payloadID = m.ConnectionID.Derive("apple-profile-" + profile.ID.String())
		data.ProfileUUID = payloadID.Derive("apple-profile").String()
		data.RelayUUID = payloadID.Derive("apple-relay").String()
		data.IdentityUUID = payloadID.Derive("apple-identity").String()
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
		if data.Password == "" {
			return nil, errors.New("Apple packaging password is missing")
		}
		identity, err := pki.PKCS12(pki.Identity{CertificatePEM: m.CertificatePEM, PrivateKeyPEM: m.PrivateKeyPEM}, c.ClientCAPEM, data.Password)
		if err != nil {
			return nil, err
		}
		certificate := applePayload("com.apple.security.pkcs12", title, payloadID, "identity", data.IdentityUUID)
		certificate["PayloadContent"], certificate["Password"] = identity, data.Password
		relay["PayloadCertificateUUID"] = certificate["PayloadUUID"]
		payloads = append(payloads, certificate)
	}
	network := applePayload("com.apple.relay.managed", title, payloadID, "relay", data.RelayUUID)
	network["Relays"] = []any{relay}
	network["UIToggleEnabled"] = true
	for key, values := range map[string][]string{"MatchDomains": domains.MatchDomains, "MatchFQDNs": domains.MatchFQDNs, "ExcludedDomains": domains.ExcludedDomains, "ExcludedFQDNs": domains.ExcludedFQDNs} {
		if len(values) > 0 {
			network[key] = values
		}
	}
	// Do not pin the public TLS key: ACME renewal must not invalidate profiles.
	payloads = append(payloads, network)
	configuration := applePayload("Configuration", title, payloadID, "profile", data.ProfileUUID)
	configuration["PayloadContent"] = payloads
	raw, err := plist.MarshalIndent(configuration, plist.XMLFormat, "  ")
	if err != nil {
		return nil, err
	}
	configs = append(configs, model.ConfigExport{ConnectionID: m.ConnectionID, Kind: model.ConfigAppleRelay, Slug: "apple-relay", Name: title, Client: "apple-relay", ContentType: "application/x-apple-aspen-config", Config: string(raw)})
	return configs, nil
}

func applePayload(kind, title string, id util.UUID, suffix string, stableID string) map[string]any {
	if stableID == "" {
		stableID = id.Derive("apple-" + suffix).String()
	}
	return map[string]any{"PayloadType": kind, "PayloadVersion": 1, "PayloadUUID": stableID, "PayloadIdentifier": "app.lazgate.relay." + id.String() + "." + suffix, "PayloadDisplayName": title}
}
