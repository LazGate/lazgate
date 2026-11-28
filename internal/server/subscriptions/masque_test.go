package subscriptions

import (
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"howett.net/plist"
	masqueconfig "laz/internal/common/protocol/masque/config"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/pki"
	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

func TestMasqueAppleRelay(t *testing.T) {
	for _, mode := range []masqueconfig.AuthMode{masqueconfig.Basic, masqueconfig.ClientCertificate} {
		t.Run(string(mode), func(t *testing.T) {
			settings := masqueconfig.Defaults()
			settings.AuthMode = mode
			settings.Listeners = append(settings.Listeners, masqueconfig.Listener{Transport: masqueconfig.HTTP2, Port: 8443})
			raw, err := json.Marshal(settings)
			if err != nil {
				t.Fatal(err)
			}
			config := model.MasqueNodeConfig{EndpointHost: "vpn.example.com", SettingsJSON: string(raw)}
			material := model.MasqueConnectionMaterial{ConnectionID: util.New(), Password: "test-password"}
			if mode == masqueconfig.ClientCertificate {
				now := time.Now()
				ca, err := pki.NewAuthority("Test CA", now, now.Add(24*time.Hour))
				if err != nil {
					t.Fatal(err)
				}
				identity, err := pki.IssueClient(ca, material.ConnectionID.String(), now, now.Add(time.Hour))
				if err != nil {
					t.Fatal(err)
				}
				config.ClientCAPEM = ca.CertificatePEM
				material.CertificatePEM, material.PrivateKeyPEM = identity.CertificatePEM, identity.PrivateKeyPEM
			}
			configs, err := MasqueRepresentation(config, material, "Phone", model.AppleRepresentationData{Password: "test-packaging-password"}, "apple-relay", model.ClientProfile{})
			if err != nil {
				t.Fatal(err)
			}
			if len(configs) != 1 {
				t.Fatalf("exports: %d", len(configs))
			}
			apple := configs[len(configs)-1]
			if apple.Kind != model.ConfigAppleRelay || apple.ContentType != "application/x-apple-aspen-config" {
				t.Fatal("wrong Apple export")
			}
			var profile map[string]any
			if _, err := plist.Unmarshal([]byte(apple.Config), &profile); err != nil {
				t.Fatal(err)
			}
			payloads := profile["PayloadContent"].([]any)
			network := payloads[len(payloads)-1].(map[string]any)
			relays := network["Relays"].([]any)
			if len(relays) != 1 {
				t.Fatal("listeners must be alternatives, not a relay chain")
			}
			relay := relays[0].(map[string]any)
			if relay["HTTP3RelayURL"] != "https://vpn.example.com:443/.well-known/masque/udp/{target_host}/{target_port}/" || relay["HTTP2RelayURL"] != "https://vpn.example.com:8443/.well-known/masque/udp/{target_host}/{target_port}/" {
				t.Fatal("wrong relay endpoints")
			}
			if _, pinned := relay["RawPublicKeys"]; pinned {
				t.Fatal("ACME keys must not be pinned")
			}
			if mode == masqueconfig.Basic {
				header := relay["AdditionalHTTPHeaderFields"].(map[string]any)
				if header["Proxy-Authorization"] != "Basic "+base64.StdEncoding.EncodeToString([]byte(material.ConnectionID.String()+":"+material.Password)) {
					t.Fatal("wrong credentials")
				}
				var upstream map[string]string
				basic, err := MasqueRepresentation(config, material, "Phone", model.AppleRepresentationData{}, "masque-http3-443", model.ClientProfile{})
				if err != nil || len(basic) != 1 {
					t.Fatalf("basic export: %v, %v", basic, err)
				}
				if err := json.Unmarshal([]byte(basic[0].Config), &upstream); err != nil {
					t.Fatal(err)
				}
				if upstream["username"] != material.ConnectionID.String() || upstream["transport"] != "http3" {
					t.Fatal("wrong upstream credentials")
				}
			} else {
				identity := payloads[0].(map[string]any)
				if relay["PayloadCertificateUUID"] != identity["PayloadUUID"] {
					t.Fatal("missing identity reference")
				}
				key, cert, chain, err := pkcs12.DecodeChain(identity["PayloadContent"].([]byte), identity["Password"].(string))
				if err != nil || key == nil || cert == nil || len(chain) != 1 {
					t.Fatalf("invalid PKCS12: %v", err)
				}
				if err := cert.CheckSignatureFrom(chain[0]); err != nil {
					t.Fatal(err)
				}
				if cert.Subject.CommonName != material.ConnectionID.String() {
					t.Fatal("wrong client identity")
				}
			}
		})
	}
}
