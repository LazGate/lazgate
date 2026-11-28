package subscriptions

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	nativeawg "laz/internal/server/agent/amnezia/config"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	awgconfig "laz/internal/common/protocol/amnezia/config"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func TestHiddifyAWGParameters(t *testing.T) {
	for _, ipv6 := range []bool{false, true} {
		for _, zeros := range []bool{false, true} {
			t.Run(fmt.Sprintf("%t-%t", ipv6, zeros), func(t *testing.T) {
				c := completeNodeConfig()
				c.NodeID = util.New()
				c.OutgoingIPv6 = ipv6
				key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
				c.ServerPrivateKey = key
				c.ServerPublicKey = key
				c.HeaderProtectionKey = key
				c.H1 = "100-110"
				c.ContentPaddingAddition = "0-20"
				c.TimingsJSON = `{"RekeyAfterTime":"100-120","RekeyTimeout":"0","RejectAfterTime":"180","KeepaliveTimeout":"10-12","MaxHandshakeAttempts":"7"}`
				c.I1 = "<b 0x0102><r 3><rc 4><rd 5><t>"
				c.I5 = ""
				c.RandomTrailers = !zeros
				c.DisableCookies = !zeros
				if zeros {
					c.JC = 0
					c.JMin = 0
					c.JMax = 0
					c.PersistentKeepalive = 0
					c.HeaderProtectionKey = ""
					c.S1 = 0
					c.S2 = 0
					c.S3 = 0
					c.S4 = 0
				}
				if ipv6 {
					c.EndpointHost = "2001:db8::1"
					c.ClientRouteAllowedIPs += ", ::/0"
				}
				m := model.AmneziaWGConnectionMaterial{ClientPrivateKey: key, PresharedKey: key, AssignedIPv4: "10.8.1.2"}
				out := Export{Name: "LazGate AWG test"}
				if err := (hiddifyAWGAdapter{}).BuildAmnezia(&out, c, m, model.ClientProfile{}); err != nil {
					t.Fatal(err)
				}
				var cfg struct {
					Endpoints []map[string]any `json:"endpoints"`
				}
				if err := json.Unmarshal([]byte(out.Body), &cfg); err != nil {
					t.Fatal(err)
				}
				ep := cfg.Endpoints[0]
				a := ep["awg"].(map[string]any)
				peer := ep["peers"].([]any)[0].(map[string]any)
				want := map[string]any{"jc": float64(c.JC), "jmin": float64(c.JMin), "jmax": float64(c.JMax), "s1": float64(c.S1), "s2": float64(c.S2), "s3": float64(c.S3), "s4": float64(c.S4), "h1": c.H1, "h2": c.H2, "h3": c.H3, "h4": c.H4, "i1": c.I1, "i2": c.I2, "i3": c.I3, "i4": c.I4, "i5": "", "header_protection_key": hex.EncodeToString(bytes.Repeat([]byte{7}, 32)), "content_padding_addition": "0-20", "rekey_after_time": "100-120", "rekey_timeout": "0", "reject_after_time": "180", "keepalive_timeout": "10-12", "max_handshake_attempts": "7", "random_trailers": !zeros, "disable_cookies": !zeros}
				if c.HeaderProtectionKey == "" {
					delete(want, "header_protection_key")
				}
				if !reflect.DeepEqual(a, want) {
					t.Fatal("AWG parameter loss")
				}
				if peer["address"] != c.EndpointHost || peer["port"] != float64(c.EndpointPort) || peer["public_key"] != key || peer["preshared_key"] != key || peer["persistent_keepalive_interval"] != float64(c.PersistentKeepalive) {
					t.Fatal("peer parameter loss")
				}
				if ep["private_key"] != key || ep["mtu"] != float64(c.MTU) || ep["mtu_discovery"] != false || out.ContentType != "application/json" {
					t.Fatal("endpoint parameter loss")
				}
				addresses := []any{"10.8.1.2/32"}
				allowed := []any{"0.0.0.0/0"}
				if ipv6 {
					ip, _ := awgconfig.TunnelIPv6(c.NodeID, m.AssignedIPv4)
					addresses = append(addresses, ip.String()+"/128")
					allowed = append(allowed, "::/0")
				}
				if !reflect.DeepEqual(ep["address"], addresses) || !reflect.DeepEqual(peer["allowed_ips"], allowed) {
					t.Fatal("address or AllowedIPs changed")
				}
				if dir := os.Getenv("LAZ_HIDDIFY_FIXTURE_DIR"); dir != "" {
					if err := os.MkdirAll(dir, 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("matrix-%t-%t.json", ipv6, zeros)), []byte(out.Body), 0600); err != nil {
						t.Fatal(err)
					}
				}
			})
		}
	}
}

func TestHiddifyAWGCompatibility(t *testing.T) {
	for _, field := range append([]string{"ContentPaddingAddition"}, awgconfig.Timings...) {
		c := amneziaSettings(completeNodeConfig())
		if field == "ContentPaddingAddition" {
			c.ContentPaddingAddition = "(off)"
		} else {
			b, _ := json.Marshal(map[string]string{field: "(off)"})
			c.TimingsJSON = string(b)
		}
		err := amneziaCompatibility("hiddify", c)
		if err == nil || !strings.Contains(err.Error(), field) {
			t.Fatal("missing precise off rejection", field, err)
		}
	}
	for _, dns := range []string{"10.8.1.1", "127.0.0.1", "fe80::1"} {
		c := amneziaSettings(completeNodeConfig())
		c.DNS = dns
		c.AllowedIPs = "0.0.0.0/0, ::/0"
		c.OutgoingIPv6 = true
		if err := amneziaCompatibility("hiddify", c); err == nil {
			t.Fatal("private DNS accepted")
		}
	}
	c := amneziaSettings(completeNodeConfig())
	c.AllowedIPs = "10.0.0.0/8"
	if err := amneziaCompatibility("hiddify", c); err == nil {
		t.Fatal("unreachable DNS accepted")
	}
}

func TestHiddifyAWGCatalogExplainsIncompatibility(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*model.AmneziaWGNodeConfig)
		want   string
	}{
		{"padding-off", func(c *model.AmneziaWGNodeConfig) { c.ContentPaddingAddition = "(off)" }, "ContentPaddingAddition = (off)"},
		{"timer-off", func(c *model.AmneziaWGNodeConfig) { c.TimingsJSON = `{"RekeyAfterTime":"(off)"}` }, "RekeyAfterTime = (off)"},
		{"private-dns", func(c *model.AmneziaWGNodeConfig) { c.DNS = "10.8.1.1"; c.ClientRouteAllowedIPs = "0.0.0.0/0" }, "does not import private AWG DNS"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, connection := exportFixture(t, model.ProtocolAmneziaWG, false)
			config, err := st.GetAmneziaWGNodeConfig(connection.NodeID)
			if err != nil {
				t.Fatal(err)
			}
			tc.change(&config)
			if err = st.UpdateAmneziaWGNodeConfig(config, config.ConfigVersionMS, 1, nil); err != nil {
				t.Fatal(err)
			}
			exporter := NewExporter(st)
			catalog, err := exporter.Catalog(connection.NodeID)
			if err != nil {
				t.Fatal(err)
			}
			for _, choice := range catalog {
				if choice.ID != "hiddify-awg" {
					continue
				}
				if !strings.Contains(choice.UnavailableReason, tc.want) {
					t.Fatalf("missing specific reason: %q", choice.UnavailableReason)
				}
				_, err = exporter.Build(connection.UserID, connection.ID, choice.ID, "")
				if err == nil || ExportErrorMessage(err) != choice.UnavailableReason {
					t.Fatalf("catalog/export mismatch: %q, %v", choice.UnavailableReason, err)
				}
				return
			}
			t.Fatal("incompatible Hiddify representation disappeared")
		})
	}
}

func TestHiddifyAWGExport(t *testing.T) {
	st, c := exportFixture(t, model.ProtocolAmneziaWG, false)
	e := NewExporter(st)
	out, err := e.Build(c.UserID, c.ID, "hiddify-awg", "")
	if err != nil {
		t.Fatal(err)
	}
	if out.Routing || !out.Subscription || !out.QR || !out.Download || out.Client != "hiddify" || out.FileExtension() != "json" {
		t.Fatal("delivery metadata")
	}
	sub := "https://example.test/export/token?client=hiddify&representation=hiddify-awg"
	if out.SubscriptionImportURL(sub) != "hiddify://import/"+sub {
		t.Fatal("import URL")
	}
	if _, err = e.Build(c.UserID, c.ID, "hiddify-awg", "all"); err == nil {
		t.Fatal("fake routing")
	}
	if _, err = e.Build(util.New(), c.ID, "hiddify-awg", ""); err == nil {
		t.Fatal("foreign owner")
	}
	before, _ := st.GetAmneziaWGConnectionMaterial(c.ID)
	_, _ = e.Build(c.UserID, c.ID, "hiddify-awg", "")
	after, _ := st.GetAmneziaWGConnectionMaterial(c.ID)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("credentials changed")
	}
}

func TestHiddifyAWGNetwork(t *testing.T) {
	if os.Getenv("LAZ_TEST_HIDDIFY_NETWORK") != "1" {
		t.Skip("set LAZ_TEST_HIDDIFY_NETWORK=1 for isolated AWG 3.1 integration")
	}
	for _, tc := range []struct{ endpoint6, tunnel6 bool }{{false, false}, {true, false}, {true, true}} {
		t.Run(fmt.Sprintf("endpoint6-%t-tunnel6-%t", tc.endpoint6, tc.tunnel6), func(t *testing.T) { testHiddifyAWGNetwork(t, tc.endpoint6, tc.tunnel6) })
	}
}
func testHiddifyAWGNetwork(t *testing.T, endpoint6, tunnel6 bool) {
	c := completeNodeConfig()
	c.NodeID = util.New()
	c.EndpointHost = "198.19.0.2"
	if endpoint6 {
		c.EndpointHost = "fd19:1::2"
	}
	c.OutgoingIPv6 = tunnel6
	if tunnel6 {
		c.ClientRouteAllowedIPs += ", ::/0"
	}
	c.DNS = "1.1.1.1"
	var err error
	c.ServerPrivateKey, c.ServerPublicKey, err = nativeawg.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	private, public, err := nativeawg.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	psk, err := nativeawg.GeneratePresharedKey()
	if err != nil {
		t.Fatal(err)
	}
	c.HeaderProtectionKey, err = nativeawg.GeneratePresharedKey()
	if err != nil {
		t.Fatal(err)
	}
	c.ContentPaddingAddition = "0-20"
	c.TimingsJSON = `{"RekeyAfterTime":"100-120","RekeyTimeout":"4-6","RejectAfterTime":"180","KeepaliveTimeout":"10-12","MaxHandshakeAttempts":"7"}`
	c.RandomTrailers = true
	c.DisableCookies = true
	c.H1 = "100-110"
	c.I1 = "<b 0x0102><r 3><rc 4><rd 5><t>"
	c.I5 = ""
	m := model.AmneziaWGConnectionMaterial{ClientPrivateKey: private, ClientPublicKey: public, PresharedKey: psk, AssignedIPv4: "10.8.1.2"}
	out := Export{Name: "LazGate AWG network"}
	if err := (hiddifyAWGAdapter{}).BuildAmnezia(&out, c, m, model.ClientProfile{}); err != nil {
		t.Fatal(err)
	}
	data := []byte(out.Body)
	dir := t.TempDir()
	if err = os.WriteFile(filepath.Join(dir, "client.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	conf, err := RenderClientConf(c, m)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(conf, "\n") {
		key, _, _ := strings.Cut(line, " = ")
		switch key {
		case "DNS", "MTU", "Address", "Endpoint":
			continue
		case "PrivateKey":
			line = "PrivateKey = " + c.ServerPrivateKey
		case "PublicKey":
			line = "PublicKey = " + public
		case "AllowedIPs":
			line = "AllowedIPs = " + m.AssignedIPv4 + "/32"
			if tunnel6 {
				ip, _ := awgconfig.TunnelIPv6(c.NodeID, m.AssignedIPv4)
				line += ", " + ip.String() + "/128"
			}
		case "[Interface]":
			line += "\nListenPort = 51820"
		}
		lines = append(lines, line)
	}
	if err = os.WriteFile(filepath.Join(dir, "server.conf"), []byte(strings.Join(lines, "\n")), 0600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("python3", "../../../deploy/dev/hiddify-awg-check/network.py", dir)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("AWG network: %v\n%s", err, output)
	} else {
		t.Log(string(output))
	}
}
