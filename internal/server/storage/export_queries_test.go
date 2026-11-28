package store

import (
	"encoding/json"
	"testing"

	masqueconfig "laz/internal/common/protocol/masque/config"
	"laz/internal/server/common/model"
	"laz/internal/server/subscriptions"
)

func TestExportSQLQueryCounts(t *testing.T) {
	for _, protocol := range []model.Protocol{model.ProtocolHysteria2, model.ProtocolAmneziaWG, model.ProtocolMasque} {
		t.Run(string(protocol), func(t *testing.T) {
			raw := openTargetSQLite(t)
			st, err := WrapSecrets(raw, "")
			if err != nil {
				t.Fatal(err)
			}
			u := mustCreateUser(t, st, "query-test")
			kind := model.NodeTypeNativeHy2
			if protocol == model.ProtocolAmneziaWG {
				kind = model.NodeTypeNativeAmneziaWG
			}
			if protocol == model.ProtocolMasque {
				kind = model.NodeTypeNativeMasque
			}
			n := mustCreateNode(t, st, kind, "query-node")
			bundle := model.ConnectionBundle{Connection: model.Connection{UserID: u.ID, NodeID: n.ID, Name: "Phone", Protocol: protocol}}
			choice := "hy2-uri"
			switch protocol {
			case model.ProtocolHysteria2:
				_, err = st.CreateHysteria2NodeConfig(model.Hysteria2NodeConfig{NodeID: n.ID, EndpointHost: "vpn.example", EndpointPort: 443})
				bundle.Hysteria2Material = &model.Hysteria2ConnectionMaterial{Password: "test", PasswordHash: "hash"}
			case model.ProtocolAmneziaWG:
				_, err = st.CreateAmneziaWGNodeConfig(testAmneziaWGNodeConfig(n.ID))
				bundle.AmneziaWGMaterial = &model.AmneziaWGConnectionMaterial{ClientPrivateKey: "test", ClientPublicKey: "test", PresharedKey: "test", AssignedIPv4: "10.8.1.2"}
				choice = "amnezia-conf"
			case model.ProtocolMasque:
				settings, _ := json.Marshal(masqueconfig.Defaults())
				_, err = st.CreateMasqueNodeConfig(model.MasqueNodeConfig{NodeID: n.ID, EndpointHost: "vpn.example", SettingsJSON: string(settings)})
				bundle.MasqueMaterial = &model.MasqueConnectionMaterial{Password: "test", PasswordHash: "hash"}
				choice = "apple-relay"
			}
			if err != nil {
				t.Fatal(err)
			}
			bundle, err = st.CreateConnectionBundle(bundle)
			if err != nil {
				t.Fatal(err)
			}
			original := raw.rebinder
			count := 0
			raw.rebinder = func(q string) string { count++; return original(q) }
			exporter := subscriptions.NewExporter(st)
			if _, err = exporter.Build(u.ID, bundle.Connection.ID, choice, ""); err != nil {
				t.Fatal(err)
			}
			cold := count
			count = 0
			if _, err = exporter.Build(u.ID, bundle.Connection.ID, choice, ""); err != nil {
				t.Fatal(err)
			}
			warm := count
			t.Logf("%s: cold=%d warm=%d SQL statements", choice, cold, warm)
			expected := 5
			if protocol == model.ProtocolMasque {
				expected = 7 // Includes the selected Apple routing profile.
				if cold != 8 {
					t.Fatalf("cold Apple query count=%d", cold)
				}
			}
			if warm != expected {
				t.Fatalf("warm query count=%d, want %d", warm, expected)
			}
			if protocol == model.ProtocolHysteria2 {
				count = 0
				if _, err = exporter.Build(u.ID, bundle.Connection.ID, "happ-subscription", "all"); err != nil {
					t.Fatal(err)
				}
				t.Logf("happ-subscription: %d SQL statements", count)
				for _, id := range []string{"hiddify-subscription", "v2box-subscription", "karing-config", "clash-mi-config", "sing-box-config", "v2box-config"} {
					profiles := []string{""}
					expected := 5
					if id == "sing-box-config" || id == "v2box-config" || id == "clash-mi-config" || id == "karing-config" {
						profiles = []string{"all", "blocked-tg", "blocked-social-ai"}
						expected = 6
					}
					for _, profile := range profiles {
						count = 0
						if _, err = exporter.Build(u.ID, bundle.Connection.ID, id, profile); err != nil {
							t.Fatal(err)
						}
						t.Logf("%s/%s: %d SQL statements", id, profile, count)
						if count != expected {
							t.Fatal("unexpected SQL count", id, count)
						}
					}
				}

				if count != 6 {
					t.Fatal("unexpected subscription query count")
				}
			}
		})
	}
}
