package subscriptions

import (
	"encoding/json"
	"fmt"
	"gopkg.in/yaml.v3"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"net/url"
	"strings"
	"testing"
)

func TestGroupExports(t *testing.T) {
	st, awg := exportFixture(t, model.ProtocolAmneziaWG, false)
	groupID := awg.ID
	ids := []util.UUID{}
	for i := 0; i < 2; i++ {
		n, err := st.CreateNode(model.Node{Name: fmt.Sprintf("Main %d", i), Type: model.NodeTypeNativeHy2})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = st.CreateHysteria2NodeConfig(model.Hysteria2NodeConfig{NodeID: n.ID, EndpointHost: "vpn.example.com", EndpointPort: 443}); err != nil {
			t.Fatal(err)
		}
		b, err := st.CreateConnectionBundle(model.ConnectionBundle{GroupID: groupID, Connection: model.Connection{UserID: awg.UserID, NodeID: n.ID, Name: "Phone", Protocol: model.ProtocolHysteria2}, Hysteria2Material: &model.Hysteria2ConnectionMaterial{Password: "secret", PasswordHash: "hash"}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, b.Connection.ID)
	}
	exporter := NewExporter(st)
	for _, protocol := range []string{"hysteria2", "amneziawg", "hysteria2+amneziawg"} {
		want := 3
		if protocol == "hysteria2" {
			want = 2
		}
		if protocol == "amneziawg" {
			want = 1
		}
		for _, id := range []string{"clash-mi-config", "karing-config", "hiddify-subscription"} {
			t.Run(protocol+"/"+id, func(t *testing.T) {
				profile := "blocked-tg"
				if id == "hiddify-subscription" {
					profile = ""
				}
				out, err := exporter.BuildGroup(awg.UserID, groupID, protocol, id, profile)
				if err != nil {
					t.Fatal(err)
				}
				var doc map[string]any
				if id == "clash-mi-config" {
					if err = yaml.Unmarshal([]byte(out.Body), &doc); err != nil {
						t.Fatal(err)
					}
					if len(doc["proxies"].([]any)) != want {
						t.Fatal("missing proxies")
					}
					if len(doc["rules"].([]any)) < 20 {
						t.Fatal("lost routing")
					}
				} else {
					if err = json.Unmarshal([]byte(out.Body), &doc); err != nil {
						t.Fatal(err)
					}
					count := 0
					for _, key := range []string{"outbounds", "endpoints"} {
						if list, ok := doc[key].([]any); ok {
							for _, v := range list {
								kind := v.(map[string]any)["type"]
								if kind == "hysteria2" || kind == "wireguard" || kind == "awg" {
									count++
								}
							}
						}
					}
					if count != want {
						t.Fatalf("got %d nodes want %d", count, want)
					}
				}
				if id == "karing-config" {
					token, err := st.ConnectionGroupToken(groupID)
					if err != nil {
						t.Fatal(err)
					}
					path, err := out.SubscriptionPath(token.String()[:13], protocol, profile)
					if err != nil {
						t.Fatal(err)
					}
					subscription := "https://example.test" + path
					if err = out.BindSubscriptionURL(subscription); err != nil {
						t.Fatal(err)
					}
					var c karingConfig
					if err = json.Unmarshal([]byte(out.Body), &c); err != nil {
						t.Fatal(err)
					}
					for _, set := range c.Route.RuleSet {
						u, err := url.Parse(set.URL)
						link, ok := ParseLink(u.Path)
						if err != nil || !ok || !link.Rules || link.Protocol != protocol || link.Profile != profile {
							t.Fatal("group rule URL lost scope", set.URL)
						}
					}
				}
			})
		}
	}
	for _, id := range []string{"happ-subscription", "sing-box-config"} {
		out, err := exporter.BuildGroup(awg.UserID, groupID, "hysteria2", id, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, connectionID := range ids {
			if !strings.Contains(out.Body, connectionID.String()) {
				t.Fatal("missing HY2 credentials")
			}
		}
	}
	if _, err := exporter.BuildGroup(util.New(), groupID, "hysteria2", "happ-subscription", ""); err == nil {
		t.Fatal("cross-user export allowed")
	}
	if _, err := exporter.BuildGroup(awg.UserID, groupID, "hysteria2+amneziawg", "happ-subscription", ""); err == nil {
		t.Fatal("unsupported mixed export allowed")
	}
	if _, err := st.UpdateConnectionDesiredStatus(ids[0], model.ConnectionStatusHeld); err != nil {
		t.Fatal(err)
	}
	out, err := exporter.BuildGroup(awg.UserID, groupID, "hysteria2", "happ-subscription", "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.Body, ids[0].String()) || !strings.Contains(out.Body, ids[1].String()) {
		t.Fatal("held connection not excluded")
	}
	if _, err := st.UpdateUserStatus(awg.UserID, model.UserStatusHeld); err != nil {
		t.Fatal(err)
	}
	if _, err := exporter.BuildGroup(awg.UserID, groupID, "hysteria2", "happ-subscription", ""); err == nil {
		t.Fatal("held user allowed")
	}
}

func TestMultipleAmneziaGroupExports(t *testing.T) {
	st, first := exportFixture(t, model.ProtocolAmneziaWG, false)
	node, err := st.CreateNode(model.Node{Name: "Reserve", Type: model.NodeTypeNativeAmneziaWG})
	if err != nil {
		t.Fatal(err)
	}
	config, err := st.GetAmneziaWGNodeConfig(first.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	config.NodeID = node.ID
	if _, err = st.CreateAmneziaWGNodeConfig(config); err != nil {
		t.Fatal(err)
	}
	material, err := st.GetAmneziaWGConnectionMaterial(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	material.NodeID = node.ID
	material.ConnectionID = util.UUID{}
	if _, err = st.CreateConnectionBundle(model.ConnectionBundle{GroupID: first.ID, Connection: model.Connection{UserID: first.UserID, NodeID: node.ID, Name: "Phone", Protocol: model.ProtocolAmneziaWG}, AmneziaWGMaterial: &material}); err != nil {
		t.Fatal(err)
	}
	for _, client := range []string{"hiddify-subscription", "clash-mi-config", "karing-config"} {
		out, err := NewExporter(st).BuildGroup(first.UserID, first.ID, "amneziawg", client, "")
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if client == "clash-mi-config" {
			if err = yaml.Unmarshal([]byte(out.Body), &doc); err != nil {
				t.Fatal(err)
			}
			if len(doc["proxies"].([]any)) != 2 {
				t.Fatal("missing AWG peers")
			}
		} else {
			if err = json.Unmarshal([]byte(out.Body), &doc); err != nil {
				t.Fatal(err)
			}
			key := "outbounds"
			if client == "hiddify-subscription" {
				key = "endpoints"
			}
			count := 0
			for _, item := range doc[key].([]any) {
				kind := item.(map[string]any)["type"]
				if kind == "awg" || kind == "wireguard" {
					count++
				}
			}
			if count != 2 {
				t.Fatalf("%s exports %d AWG nodes", client, count)
			}
		}
	}
}
