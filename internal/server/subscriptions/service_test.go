package subscriptions

import (
	"encoding/base64"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"laz/internal/server/common/model"
	storage "laz/internal/server/storage"
)

func TestBuiltinRoutingProfiles(t *testing.T) {
	st, err := storage.OpenSQLite(t.TempDir() + "/profiles.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	service := New(st)
	for _, slug := range []string{"all", "blocked-tg", "blocked-social-ai"} {
		t.Run(slug, func(t *testing.T) {
			meta := service.ProfileMeta(slug)
			const prefix = "happ://routing/onadd/"
			if !meta.Found || !strings.HasPrefix(meta.Routing, prefix) {
				t.Fatalf("missing routing: %+v", meta)
			}
			raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(meta.Routing, prefix))
			if err != nil {
				t.Fatal(err)
			}
			var profile struct {
				GlobalProxy                                        string
				DirectIp, ProxySites, ProxyIp, BlockSites, BlockIp []string
			}
			if err := json.Unmarshal(raw, &profile); err != nil {
				t.Fatal(err)
			}
			want := "false"
			if slug == "all" {
				want = "true"
			}
			if profile.GlobalProxy != want {
				t.Fatalf("GlobalProxy = %q, want %q", profile.GlobalProxy, want)
			}
			for _, network := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "::1/128", "fc00::/7", "fe80::/10"} {
				if !slices.Contains(profile.DirectIp, network) {
					t.Fatalf("missing local network %s", network)
				}
			}
			if slug == "all" {
				if profile.ProxySites == nil || profile.ProxyIp == nil || len(profile.ProxySites)+len(profile.ProxyIp)+len(profile.BlockSites)+len(profile.BlockIp) != 0 {
					t.Fatalf("All must have empty rule lists: %s", raw)
				}
			} else if len(profile.ProxySites) == 0 || len(profile.ProxyIp) == 0 {
				t.Fatal("selective rules lost")
			}
		})
	}
}

func TestSubscriptionContainsExactlyTokenConnection(t *testing.T) {
	node := model.Node{ID: testUUID("node-1"), Name: "Amsterdam", Region: "NL-Amsterdam"}
	first := model.Connection{ID: testUUID("connection-1"), UserID: testUUID("user-1"), NodeID: node.ID, Name: "Phone", Protocol: model.ProtocolHysteria2, DesiredStatus: model.ConnectionStatusActive}
	second := model.Connection{ID: testUUID("connection-2"), UserID: testUUID("user-1"), NodeID: node.ID, Name: "Laptop", Protocol: model.ProtocolHysteria2, DesiredStatus: model.ConnectionStatusActive}
	summary := model.UserSummary{
		User: model.User{ID: testUUID("user-1")},
		Connections: []model.ConnectionSummary{
			{Connection: first, Node: node},
			{Connection: second, Node: node},
		},
		Configs: []model.IssuedConfig{
			{ConnectionID: first.ID, Kind: model.ConfigHy2URI, Name: "Phone", Config: "hysteria2://first@example:443", Status: model.StatusActive},
			{ConnectionID: second.ID, Kind: model.ConfigHy2URI, Name: "Laptop", Config: "hysteria2://second@example:443", Status: model.StatusActive},
		},
	}

	body := New(nil).HPSubscriptionBody(model.ConnectionSubscriptionToken{ConnectionID: first.ID}, summary)
	if !strings.Contains(body, "hysteria2://first@example:443") {
		t.Fatalf("selected connection missing from subscription: %q", body)
	}
	if strings.Contains(body, "second@example") {
		t.Fatalf("subscription leaked another connection: %q", body)
	}
}
