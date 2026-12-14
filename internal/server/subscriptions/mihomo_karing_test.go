package subscriptions

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	awgconfig "laz/internal/common/protocol/amnezia/config"
	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func TestClashMiKaringConnectionRepresentations(t *testing.T) {
	for _, protocol := range []model.Protocol{model.ProtocolHysteria2, model.ProtocolAmneziaWG} {
		t.Run(string(protocol), func(t *testing.T) {
			st, c := exportFixture(t, protocol, false)
			e := NewExporter(st)
			before, _ := st.GetConnection(c.ID)
			for _, client := range []string{"clash-mi", "karing"} {
				profiles := []string{"all", "blocked-tg", "blocked-social-ai"}
				for _, profile := range profiles {
					out, err := e.Build(c.UserID, c.ID, client+"-config", profile)
					if err != nil {
						t.Fatal(err)
					}
					if !out.Subscription || !out.QR || !out.Download || out.Body == "" {
						t.Fatal("missing action or empty body")
					}
					path, err := out.SubscriptionPath("fixtureTest01", "", "Юникод +#?&")
					if err != nil {
						t.Fatal(err)
					}
					subscription := "https://client.example.test" + path
					u, err := url.Parse(out.SubscriptionImportURL(subscription))
					if err != nil || u.Query().Get("url") != subscription || u.Host != "install-config" {
						t.Fatal("invalid import URL")
					}
					if client == "clash-mi" {
						if out.Kind != model.ConfigMihomoYAML || out.FileExtension() != "yaml" || out.ContentType != "application/yaml" {
							t.Fatal("wrong MIME/extension")
						}
						var config map[string]any
						if err = yaml.Unmarshal([]byte(out.Body), &config); err != nil {
							t.Fatal(err)
						}
						proxy := config["proxies"].([]any)[0].(map[string]any)
						if protocol == model.ProtocolHysteria2 {
							m, _ := st.GetHysteria2ConnectionMaterial(c.ID)
							if proxy["password"] != c.ID.String()+":"+m.Password || proxy["skip-cert-verify"] != false {
								t.Fatal("credentials or TLS lost")
							}
						} else {
							m, _ := st.GetAmneziaWGConnectionMaterial(c.ID)
							if proxy["private-key"] != m.ClientPrivateKey {
								t.Fatal("credentials lost")
							}
						}
					}
					if client == "karing" {
						if out.Kind != model.ConfigSingBoxJSON || out.FileExtension() != "json" || out.ContentType != "application/json" {
							t.Fatal("wrong Karing MIME/extension")
						}
						var cfg karingConfig
						if err = json.Unmarshal([]byte(out.Body), &cfg); err != nil {
							t.Fatal(err)
						}
						vpn := cfg.Outbounds[0].(map[string]any)
						if protocol == model.ProtocolAmneziaWG {
							m, _ := st.GetAmneziaWGConnectionMaterial(c.ID)
							if vpn["private_key"] != m.ClientPrivateKey || vpn["peers"].([]any)[0].(map[string]any)["persistent_keepalive_interval"] != float64(25) {
								t.Fatal("AWG keys/keepalive lost")
							}
						} else {
							m, _ := st.GetHysteria2ConnectionMaterial(c.ID)
							if vpn["password"] != c.ID.String()+":"+m.Password || vpn["tls"].(map[string]any)["enabled"] != true {
								t.Fatal("HY2 credentials/TLS lost")
							}
						}
					}
					// Opt-in synthetic fixtures for pinned parser and network harnesses.
					if dir := os.Getenv("LAZ_CLIENT_FIXTURE_DIR"); dir != "" {
						if err = os.MkdirAll(dir, 0700); err != nil {
							t.Fatal(err)
						}
						if client == "karing" {
							token, _ := accesstoken.New()
							base := os.Getenv("LAZ_CLIENT_FIXTURE_BASE_URL")
							if base == "" {
								base = "https://fixture.example"
							}
							if err = out.BindSubscriptionURL(base + "/s/1d0" + token.String()[:13] + "/" + profile); err != nil {
								t.Fatal(err)
							}
							p, _ := st.GetClientProfile("karing", profile)
							groups, revision, _ := karingGroups(p)
							for i := range groups {
								body, err := e.KaringRuleSet(c.UserID, c.ID, profile, revision, i)
								if err != nil {
									t.Fatal(err)
								}
								if err = os.WriteFile(filepath.Join(dir, fmt.Sprintf("karing-%s-%s.rules-%d.json", protocol, profile, i)), body, 0600); err != nil {
									t.Fatal(err)
								}
							}
						}
						name := client + "-" + string(protocol) + "-" + profile + "." + out.FileExtension()
						if err = os.WriteFile(filepath.Join(dir, name), []byte(out.Body), 0600); err != nil {
							t.Fatal(err)
						}
					}
				}
				if _, err := e.Build(util.New(), c.ID, client+"-config", ""); err == nil {
					t.Fatal("foreign owner accepted")
				}
			}

			after, _ := st.GetConnection(c.ID)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("export changed connection")
			}
		})
	}
}
func TestMihomoOrderedRouting(t *testing.T) {
	p := model.ClientProfile{Config: model.RoutingConfig{Version: 1, Default: model.RouteBlock, Rules: []model.RoutingRule{
		{Match: model.MatchIP, Value: "2001:db8::1", Action: model.RouteBlock},
		{Match: model.MatchDomain, Value: "exact.example", Action: model.RouteVPN},
		{Match: model.MatchCIDR, Value: "10.0.0.0/8", Action: model.RouteDirect},
		{Match: model.MatchSuffix, Value: "example", Action: model.RouteDirect},
	}}}
	var out Export
	if err := renderMihomo(&out, map[string]any{"name": "vpn"}, p, true, []string{"https://1.1.1.1/dns-query#vpn"}); err != nil {
		t.Fatal(err)
	}
	var c struct {
		Rules []string `yaml:"rules"`
	}
	if err := yaml.Unmarshal([]byte(out.Body), &c); err != nil {
		t.Fatal(err)
	}
	want := []string{"IP-CIDR6,2001:db8::1/128,REJECT", "DOMAIN,exact.example,vpn", "IP-CIDR,10.0.0.0/8,DIRECT", "DOMAIN-SUFFIX,example,DIRECT", "MATCH,REJECT"}
	if !reflect.DeepEqual(c.Rules, want) {
		t.Fatalf("order/action changed: %v", c.Rules)
	}
}
func TestMihomoAWGParameters(t *testing.T) {
	for _, ipv6 := range []bool{false, true} {
		for _, zeros := range []bool{false, true} {
			c := completeNodeConfig()
			c.NodeID = util.New()
			c.OutgoingIPv6 = ipv6
			key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
			c.ServerPublicKey = key
			c.ServerPrivateKey = key
			c.HeaderProtectionKey = key
			c.H1 = "100-110"
			c.ContentPaddingAddition = "0-20"
			c.TimingsJSON = `{"RekeyAfterTime":"100-120","RekeyTimeout":"0","RejectAfterTime":"180","KeepaliveTimeout":"10-12","MaxHandshakeAttempts":"7"}`
			c.RandomTrailers = !zeros
			c.DisableCookies = !zeros
			c.I1 = "<b 0x0102><r 3><rc 4><rd 5><t>"
			c.I5 = ""
			if zeros {
				c.JC = 0
				c.JMin = 0
				c.JMax = 0
				c.S1 = 12
				c.S2 = 12
				c.S3 = 12
				c.S4 = 12
				c.PersistentKeepalive = 0
			}
			if ipv6 {
				c.ClientRouteAllowedIPs += " , ::/0"
				c.DNS = "1.1.1.1, 2606:4700:4700::1111"
			}
			m := model.AmneziaWGConnectionMaterial{ClientPrivateKey: key, PresharedKey: key, AssignedIPv4: "10.8.1.2"}
			p := model.ClientProfile{Config: model.RoutingConfig{Version: 1, Default: model.RouteVPN}}
			var out Export
			if err := (mihomoAdapter{}).BuildAmnezia(&out, c, m, p); err != nil {
				t.Fatal(err)
			}
			if dir := os.Getenv("LAZ_CLIENT_FIXTURE_DIR"); dir != "" {
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("clash-mi-matrix-%t-%t.yaml", ipv6, zeros)), []byte(out.Body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var cfg map[string]any
			if err := yaml.Unmarshal([]byte(out.Body), &cfg); err != nil {
				t.Fatal(err)
			}
			proxy := cfg["proxies"].([]any)[0].(map[string]any)
			a := proxy["amnezia-wg-option"].(map[string]any)
			want := map[string]any{"version": 3, "jc": c.JC, "jmin": c.JMin, "jmax": c.JMax, "s1": c.S1, "s2": c.S2, "s3": c.S3, "s4": c.S4, "h1": c.H1, "h2": c.H2, "h3": c.H3, "h4": c.H4, "i1": c.I1, "i2": c.I2, "i3": c.I3, "i4": c.I4, "header-protection-key": key, "content-padding-addition": "0-20", "rekey-after-time": "100-120", "rekey-timeout": "0", "reject-after-time": "180", "keepalive-timeout": "10-12", "max-handshake-attempts": "7", "random-trailers": !zeros, "disable-cookies": !zeros}
			if !reflect.DeepEqual(a, want) {
				t.Fatalf("AWG field loss: got %#v want %#v", a, want)
			}
			if proxy["persistent-keepalive"] != c.PersistentKeepalive || proxy["mtu"] != c.MTU || proxy["private-key"] != key {
				t.Fatal("peer material/MTU/keepalive changed")
			}
			peer := proxy["peers"].([]any)[0].(map[string]any)
			if peer["public-key"] != key || peer["pre-shared-key"] != key || peer["server"] != c.EndpointHost || peer["port"] != c.EndpointPort {
				t.Fatal("peer changed")
			}
			routes := peer["allowed-ips"].([]any)
			if len(routes) != 1+map[bool]int{true: 1}[ipv6] {
				t.Fatal("AllowedIPs changed")
			}
			if (proxy["ipv6"] != nil) != ipv6 || cfg["ipv6"] != ipv6 {
				t.Fatal("IPv6 widened or lost")
			}
			var k Export
			if err := (karingAdapter{}).BuildAmnezia(&k, c, m, p); err != nil {
				t.Fatal(err)
			}
			if dir := os.Getenv("LAZ_CLIENT_FIXTURE_DIR"); dir != "" {
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("karing-matrix-%t-%t.json", ipv6, zeros)), []byte(k.Body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var kc karingConfig
			if err := json.Unmarshal([]byte(k.Body), &kc); err != nil {
				t.Fatal(err)
			}
			kp := kc.Outbounds[0].(map[string]any)
			if kp["server"] != c.EndpointHost || kp["server_port"] != float64(c.EndpointPort) || kp["private_key"] != key || kp["mtu"] != float64(c.MTU) {
				t.Fatal("Karing endpoint/material lost")
			}
			peerJSON := kp["peers"].([]any)[0].(map[string]any)
			if peerJSON["address"] != c.EndpointHost || peerJSON["port"] != float64(c.EndpointPort) || peerJSON["persistent_keepalive_interval"] != float64(c.PersistentKeepalive) || peerJSON["public_key"] != key || peerJSON["pre_shared_key"] != key {
				t.Fatal("Karing peer changed")
			}
			if len(kp["local_address"].([]any)) != 1+map[bool]int{true: 1}[ipv6] || !reflect.DeepEqual(peerJSON["allowed_ips"], routes) {
				t.Fatal("Karing routes/IPv6 changed")
			}
			expected := map[string]any{}
			for key, v := range want {
				expected[strings.ReplaceAll(key, "-", "_")] = v
			}
			expectedJSON, _ := json.Marshal(expected)
			actualJSON, _ := json.Marshal(kp["amnezia"])
			if string(expectedJSON) != string(actualJSON) {
				t.Fatalf("Karing AWG options changed: %s != %s", actualJSON, expectedJSON)
			}

		}
	}
}
func TestAWGCompatibilityProjection(t *testing.T) {
	for _, client := range []string{"clash-mi", "karing"} {
		for _, field := range append([]string{"ContentPaddingAddition"}, awgconfig.Timings...) {
			c := model.AmneziaRepresentationSettings{}
			if field == "ContentPaddingAddition" {
				c.ContentPaddingAddition = "(off)"
			} else {
				b, _ := json.Marshal(map[string]string{field: "(off)"})
				c.TimingsJSON = string(b)
			}
			err := amneziaCompatibility(client, c)
			if err == nil || !strings.Contains(err.Error(), field) {
				t.Fatal("off not rejected with field name", client, field, err)
			}
		}
		for _, value := range []string{"", "0", "0-12", "120"} {
			c := model.AmneziaRepresentationSettings{ContentPaddingAddition: value}
			if err := amneziaCompatibility(client, c); err != nil {
				t.Fatal(err)
			}
		}
	}
	c := model.AmneziaRepresentationSettings{DNS: "10.10.0.53", AllowedIPs: "10.10.0.0/24"}
	if err := amneziaCompatibility("clash-mi", c); err != nil {
		t.Fatal(err)
	}
	c.DNS = "1.1.1.1"
	if err := amneziaCompatibility("clash-mi", c); err == nil {
		t.Fatal("unreachable DNS accepted")
	}
	c.DNS = "2001:db8::53"
	c.AllowedIPs = "::/0"
	if err := amneziaCompatibility("clash-mi", c); err == nil {
		t.Fatal("IPv6 DNS without tunnel IPv6 accepted")
	}
}
func BenchmarkClashMiKaring(b *testing.B) {
	for _, protocol := range []model.Protocol{model.ProtocolHysteria2, model.ProtocolAmneziaWG} {
		for _, client := range []string{"clash-mi", "karing"} {
			b.Run(client+"/"+string(protocol), func(b *testing.B) {
				st, c := exportFixture(b, protocol, false, 0)
				e := NewExporter(st)
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if _, err := e.Build(c.UserID, c.ID, client+"-config", ""); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func TestClientDeliveryUnicodeAndHeaderSafety(t *testing.T) {
	for _, client := range []string{"clash-mi", "karing"} {
		out := Export{Representation: Representation{ID: client + "-config", Client: client, Subscription: true}, Name: "Телефон / +?#&\r\nUnsafe: name"}
		u, err := url.Parse(out.SubscriptionImportURL("https://client.example.test/s/1c0fixtureTest01/all?overwrite=false"))
		if err != nil || u.Query().Get("name") != out.Name {
			t.Fatal("name escaping failed")
		}
		h := out.Headers()["profile-title"]
		if strings.ContainsAny(h, "\r\n") {
			t.Fatal("header injection")
		}
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(h, "base64:"))
		if err != nil || string(decoded) != out.Name {
			t.Fatal("unicode title lost")
		}
	}
}

func TestAWGZeroPacketParametersWithoutHeaderProtection(t *testing.T) {
	c := completeNodeConfig()
	c.JC = 0
	c.JMin = 0
	c.JMax = 0
	c.S1 = 0
	c.S2 = 0
	c.S3 = 0
	c.S4 = 0
	c.PersistentKeepalive = 0
	c.ContentPaddingAddition = "0"
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	c.ServerPublicKey = key
	m := model.AmneziaWGConnectionMaterial{ClientPrivateKey: key, PresharedKey: key, AssignedIPv4: "10.8.1.2"}
	p := model.ClientProfile{Config: model.RoutingConfig{Version: 1, Default: model.RouteVPN}}
	var out Export
	if err := (mihomoAdapter{}).BuildAmnezia(&out, c, m, p); err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal([]byte(out.Body), &cfg); err != nil {
		t.Fatal(err)
	}
	a := cfg["proxies"].([]any)[0].(map[string]any)["amnezia-wg-option"].(map[string]any)
	for _, key := range []string{"jc", "jmin", "jmax", "s1", "s2", "s3", "s4"} {
		if a[key] != 0 {
			t.Fatal("zero lost", key)
		}
	}
	native, err := RenderClientConf(c, m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(native, "ContentPaddingAddition = 0\n") {
		t.Fatal("padding without HPK lost")
	}
	if dir := os.Getenv("LAZ_CLIENT_FIXTURE_DIR"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, "clash-mi-matrix-zero-unprotected.yaml"), []byte(out.Body), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
