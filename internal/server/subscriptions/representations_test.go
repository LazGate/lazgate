package subscriptions

import (
	"encoding/json"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"howett.net/plist"
	masqueconfig "laz/internal/common/protocol/masque/config"
	"laz/internal/common/util"
	nativeawg "laz/internal/server/agent/amnezia/config"
	masquesettings "laz/internal/server/agent/masque/settings"
	"laz/internal/server/common/model"
	"laz/internal/server/common/pki"
	storage "laz/internal/server/storage"
)

func exportFixture(t testing.TB, protocol model.Protocol, certificate bool, keepalive ...int) (*storage.SecureStore, model.Connection) {
	t.Helper()
	raw, err := storage.OpenSQLite(t.TempDir() + "/exports.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	st, err := storage.WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	user, err := st.CreateUser(model.User{Username: "export-test"})
	if err != nil {
		t.Fatal(err)
	}
	kind := model.NodeTypeNativeHy2
	if protocol == model.ProtocolAmneziaWG {
		kind = model.NodeTypeNativeAmneziaWG
	}
	if protocol == model.ProtocolMasque {
		kind = model.NodeTypeNativeMasque
	}
	node, err := st.CreateNode(model.Node{Name: "Test", Type: kind})
	if err != nil {
		t.Fatal(err)
	}
	connection := model.Connection{ID: util.New(), UserID: user.ID, NodeID: node.ID, Protocol: protocol, Name: "Phone"}
	bundle := model.ConnectionBundle{Connection: connection}
	switch protocol {
	case model.ProtocolHysteria2:
		_, err = st.CreateHysteria2NodeConfig(model.Hysteria2NodeConfig{NodeID: node.ID, EndpointHost: "2001:db8::1", EndpointPort: 443})
		bundle.Hysteria2Material = &model.Hysteria2ConnectionMaterial{Password: "test +/#?@:secret", PasswordHash: "test-hash"}
	case model.ProtocolAmneziaWG:
		c := completeNodeConfig()
		if len(keepalive) != 0 {
			c.PersistentKeepalive = keepalive[0]
		}
		c.NodeID = node.ID
		c.ServerPrivateKey, c.ServerPublicKey, err = nativeawg.GenerateKeyPair()
		if err != nil {
			t.Fatal(err)
		}
		c, err = st.CreateAmneziaWGNodeConfig(c)
		if err == nil && len(keepalive) != 0 {
			c.PersistentKeepalive = keepalive[0]
			err = st.UpdateAmneziaWGNodeConfig(c, c.ConfigVersionMS, 0, nil)
		}
		private, public, e := nativeawg.GenerateKeyPair()
		if e != nil {
			t.Fatal(e)
		}
		psk, e := nativeawg.GeneratePresharedKey()
		if e != nil {
			t.Fatal(e)
		}
		bundle.AmneziaWGMaterial = &model.AmneziaWGConnectionMaterial{ClientPrivateKey: private, ClientPublicKey: public, PresharedKey: psk, AssignedIPv4: "10.8.1.2"}
	case model.ProtocolMasque:
		settings := masqueconfig.Defaults()
		settings.Listeners = append(settings.Listeners, masqueconfig.Listener{Transport: masqueconfig.HTTP2, Port: 8443})
		if certificate {
			settings.AuthMode = masqueconfig.ClientCertificate
		}
		encoded, e := json.Marshal(settings)
		if e != nil {
			t.Fatal(e)
		}
		ca, e := pki.NewAuthority("Test CA", time.Now(), time.Now().Add(time.Hour))
		if e != nil {
			t.Fatal(e)
		}
		c := model.MasqueNodeConfig{NodeID: node.ID, EndpointHost: "vpn.example", SettingsJSON: string(encoded), ClientCAPEM: ca.CertificatePEM, ClientCAKeyPEM: ca.PrivateKeyPEM}
		_, err = st.CreateMasqueNodeConfig(c)
		m, e := masquesettings.NewMaterial(c, connection.ID, func() (string, error) { return "test-password", nil })
		if e != nil {
			t.Fatal(e)
		}
		bundle.MasqueMaterial = &m
	}
	if err != nil {
		t.Fatal(err)
	}
	saved, err := st.CreateConnectionBundle(bundle)
	if err != nil {
		t.Fatal(err)
	}
	return st, saved.Connection
}

func TestExportsReuseCredentialsAndCurrentSettings(t *testing.T) {
	st, c := exportFixture(t, model.ProtocolHysteria2, false)
	s := NewExporter(st)
	manual, err := s.Build(c.UserID, c.ID, "hy2-uri", "")
	if err != nil {
		t.Fatal(err)
	}
	happ, err := s.Build(c.UserID, c.ID, "happ-subscription", "all")
	if err != nil {
		t.Fatal(err)
	}
	if manual.Body != happ.Body {
		t.Fatal("representations changed credentials")
	}
	u, err := url.Parse(manual.Body)
	if err != nil {
		t.Fatal(err)
	}
	if u.Host != "[2001:db8::1]:443" || u.User.Username() != c.ID.String()+":test +/#?@:secret" {
		t.Fatal("URI escaping failed")
	}
	config, err := st.GetHysteria2NodeConfig(c.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	expected := config.ConfigVersionMS
	config.EndpointHost = "new.example"
	config.EndpointPort = 8443
	config.ConfigVersionMS++
	if err = st.UpdateHysteria2NodeConfig(config, expected, nil); err != nil {
		t.Fatal(err)
	}
	changed, err := s.Build(c.UserID, c.ID, "hy2-uri", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(changed.Body, "new.example:8443") {
		t.Fatal("stale endpoint")
	}
	if _, err = s.Build(c.UserID, c.ID, "hy2-uri", "all"); err == nil {
		t.Fatal("manual URI silently accepted routing")
	}
	if _, err = s.Build(util.New(), c.ID, "hy2-uri", ""); err == nil {
		t.Fatal("cross-user export allowed")
	}
	for _, status := range []model.ConnectionStatus{model.ConnectionStatusHeld, model.ConnectionStatusDeleted} {
		if _, err = st.UpdateConnectionDesiredStatus(c.ID, status); err != nil {
			t.Fatal(err)
		}
		if _, err = s.Build(c.UserID, c.ID, "hy2-uri", ""); err == nil {
			t.Fatal("inactive connection exported")
		}
	}
}

func TestExistingRepresentations(t *testing.T) {
	for _, tc := range []struct {
		protocol    model.Protocol
		certificate bool
		count       int
	}{{model.ProtocolAmneziaWG, false, 5}, {model.ProtocolMasque, false, 3}, {model.ProtocolMasque, true, 1}} {
		t.Run(string(tc.protocol)+map[bool]string{true: "-certificate", false: ""}[tc.certificate], func(t *testing.T) {
			st, c := exportFixture(t, tc.protocol, tc.certificate)
			s := NewExporter(st)
			choices, err := s.Catalog(c.NodeID)
			if err != nil {
				t.Fatal(err)
			}
			if len(choices) != tc.count {
				t.Fatalf("choices=%d", len(choices))
			}
			for _, choice := range choices {
				exported, e := s.Build(c.UserID, c.ID, choice.ID, "")
				if choice.UnavailableReason != "" {
					if e == nil || ExportErrorMessage(e) != choice.UnavailableReason {
						t.Fatal("catalog/build compatibility mismatch", e)
					}
					continue
				}
				if e != nil || exported.Body == "" {
					t.Fatal("export failed", e)
				}
				if _, e = s.Build(c.UserID, c.ID, choice.ID, "blocked-tg"); e == nil && !choice.Routing {
					t.Fatal("unsupported routing accepted")
				}
			}
		})
	}
}
func TestParallelAppleExportsKeepIdentity(t *testing.T) {
	st, c := exportFixture(t, model.ProtocolMasque, true)
	s := NewExporter(st)
	const count = 12
	type identity struct{ profile, relay, certificate, password string }
	results := make(chan identity, count)
	errs := make(chan error, count)
	var wg sync.WaitGroup
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := s.Build(c.UserID, c.ID, "apple-relay", "")
			if err != nil {
				errs <- err
				return
			}
			var p map[string]any
			_, err = plist.Unmarshal([]byte(result.Body), &p)
			if err != nil {
				errs <- err
				return
			}
			items := p["PayloadContent"].([]any)
			cert := items[0].(map[string]any)
			relay := items[1].(map[string]any)
			results <- identity{p["PayloadUUID"].(string), relay["PayloadUUID"].(string), cert["PayloadUUID"].(string), cert["Password"].(string)}
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	var first identity
	for result := range results {
		if first.profile == "" {
			first = result
		}
		if result != first {
			t.Fatal("Apple identity changed during parallel exports")
		}
	}
	material, err := st.GetMasqueConnectionMaterial(c.ID)
	if err != nil || material.PrivateKeyPEM == "" {
		t.Fatal("missing original identity", err)
	}
}
func BenchmarkRepresentationExport(b *testing.B) {
	for _, tc := range []struct {
		name           string
		protocol       model.Protocol
		certificate    bool
		representation string
	}{{"hy2", model.ProtocolHysteria2, false, "hy2-uri"}, {"happ", model.ProtocolHysteria2, false, "happ-subscription"}, {"amnezia", model.ProtocolAmneziaWG, false, "amnezia-native-conf"}, {"apple-basic", model.ProtocolMasque, false, "apple-relay"}, {"apple-certificate", model.ProtocolMasque, true, "apple-relay"}} {
		b.Run(tc.name, func(b *testing.B) {
			st, c := exportFixture(b, tc.protocol, tc.certificate)
			s := NewExporter(st)
			if _, err := s.Build(c.UserID, c.ID, tc.representation, ""); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := s.Build(c.UserID, c.ID, tc.representation, ""); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkAppleCold(b *testing.B) {
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		st, c := exportFixture(b, model.ProtocolMasque, true)
		exporter := NewExporter(st)
		b.StartTimer()
		if _, err := exporter.Build(c.UserID, c.ID, "apple-relay", ""); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRepresentationParallel(b *testing.B) {
	for _, tc := range []struct {
		name           string
		protocol       model.Protocol
		representation string
	}{
		{"happ", model.ProtocolHysteria2, "happ-subscription"},
		{"amnezia", model.ProtocolAmneziaWG, "amnezia-native-conf"},
		{"apple-certificate", model.ProtocolMasque, "apple-relay"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			st, c := exportFixture(b, tc.protocol, true)
			exporter := NewExporter(st)
			if _, err := exporter.Build(c.UserID, c.ID, tc.representation, ""); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					if _, err := exporter.Build(c.UserID, c.ID, tc.representation, ""); err != nil {
						b.Error(err)
						return
					}
				}
			})
		})
	}
}

func TestHysteriaObfuscationCompatibilityByRepresentation(t *testing.T) {
	for _, tc := range []struct {
		name, obfs string
		enabled    bool
		count      int
	}{
		{"off", "", false, 7}, {"disabled-gecko", "gecko", false, 7},
		{"salamander", "salamander", true, 7}, {"gecko", "gecko", true, 1},
		{"unknown", "unknown", true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, c := exportFixture(t, model.ProtocolHysteria2, false)
			before, err := st.GetHysteria2ConnectionMaterial(c.ID)
			if err != nil {
				t.Fatal(err)
			}
			config, err := st.GetHysteria2NodeConfig(c.NodeID)
			if err != nil {
				t.Fatal(err)
			}
			expected := config.ConfigVersionMS
			config.ConfigVersionMS++
			config.ObfsEnabled = tc.enabled
			config.ObfsType = tc.obfs
			config.ObfsPassword = "obfs +/#?@:secret"
			if err = st.UpdateHysteria2NodeConfig(config, expected, nil); err != nil {
				t.Fatal(err)
			}
			exporter := NewExporter(st)
			choices, err := exporter.Catalog(c.NodeID)
			compatible := choices[:0]
			for _, choice := range choices {
				if choice.UnavailableReason == "" {
					compatible = append(compatible, choice)
				}
			}
			choices = compatible
			if (err != nil && tc.count != 0) || len(choices) != tc.count {
				t.Fatalf("catalog: %d choices, error %v", len(choices), err)
			}
			if tc.count == 1 && choices[0].ID != "hy2-uri" {
				t.Fatal("Gecko did not select manual URI")
			}
			for _, id := range []string{"hy2-uri", "happ-subscription"} {
				exported, err := exporter.Build(c.UserID, c.ID, id, "")
				allowed := tc.count >= 4 || tc.count == 1 && id == "hy2-uri"
				if !allowed {
					if err == nil {
						t.Fatal("incompatible export allowed", id)
					}
					if tc.obfs == "gecko" && !strings.Contains(ExportErrorMessage(err), "Happ") {
						t.Fatal("missing client-specific reason", err)
					}
					continue
				}
				if err != nil {
					t.Fatal(err)
				}
				uri, err := url.Parse(exported.Body)
				if err != nil {
					t.Fatal(err)
				}
				if uri.User.Username() != c.ID.String()+":"+before.Password {
					t.Fatal("credentials changed")
				}
				if tc.enabled {
					if uri.Query().Get("obfs") != tc.obfs || uri.Query().Get("obfs-password") != config.ObfsPassword {
						t.Fatal("obfuscation parameters lost")
					}
				} else if uri.Query().Has("obfs") || uri.Query().Has("obfs-password") {
					t.Fatal("disabled obfuscation leaked into URI")
				}
			}
			after, err := st.GetHysteria2ConnectionMaterial(c.ID)
			if err != nil || before != after {
				t.Fatal("export modified credentials", err)
			}
		})
	}
}
