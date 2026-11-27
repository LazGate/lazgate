package web

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"laz/internal/server/common/storageerrors"

	hy2config "laz/internal/common/protocol/hysteria/config"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/preflight"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"

	store "laz/internal/server/storage"
	"net/http/httptest"
	"testing"
)

func TestNetworkSettingsAPIBothProtocols(t *testing.T) {
	for _, kind := range []model.NodeType{model.NodeTypeNativeHy2, model.NodeTypeNativeAmneziaWG} {
		t.Run(string(kind), func(t *testing.T) {
			raw, err := store.OpenSQLite(t.TempDir() + "/db")
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			st, err := store.WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131615161718191a1b1c1d1e1f")
			if err != nil {
				t.Fatal(err)
			}
			node, err := st.CreateNode(model.Node{Name: "vpn", Type: kind})
			if err != nil {
				t.Fatal(err)
			}
			e := ddns.Entry{ID: util.New(), Name: "DNS", Provider: ddns.Dynv6, Domain: "v6.rocks", Subdomain: "harbor", ZoneID: "42", Token: "secret"}
			if err = st.SaveDDNS(context.Background(), e, true); err != nil {
				t.Fatal(err)
			}
			network := &provisioning.NetworkSettings{OutgoingIPv6: provisioning.IPv6On, DDNS: &ddns.Installation{EntryID: e.ID, Subdomain: "silver", IPMode: "dual", IPv4: "auto", IPv6: "auto"}}
			body := map[string]any{"endpoint_host": "ignored.example.com", "endpoint_port": 443, "network": network}
			if kind == model.NodeTypeNativeHy2 {
				config := hy2config.Defaults()
				encoded, _ := json.Marshal(config)
				c, err := st.CreateHysteria2NodeConfig(model.Hysteria2NodeConfig{NodeID: node.ID, EndpointHost: "old.example.com", EndpointPort: 443, SettingsJSON: string(encoded)})
				if err != nil {
					t.Fatal(err)
				}
				body["config_version_ms"] = c.ConfigVersionMS
				body["settings"] = config
			} else {
				c, err := st.CreateAmneziaWGNodeConfig(model.AmneziaWGNodeConfig{NodeID: node.ID, EndpointHost: "old.example.com", ServerPrivateKey: "private", ServerPublicKey: "public", HeaderProtectionKey: base64.StdEncoding.EncodeToString(make([]byte, 32)), H1: "1", H2: "2", H3: "3", H4: "4", S1: 12, S2: 12, S3: 12, S4: 12})
				if err != nil {
					t.Fatal(err)
				}
				for k, v := range map[string]any{"config_version_ms": c.ConfigVersionMS, "dns": "1.1.1.1", "server_ipv4": "10.8.1.1", "prefix": 24, "mtu": 1280, "persistent_keepalive": 25, "jc": 4, "jmin": 40, "jmax": 70, "s1": 12, "s2": 12, "s3": 12, "s4": 12, "h1": "1", "h2": "2", "h3": "3", "h4": "4", "route_mode": "all", "ipv6_mode": "all"} {
					body[k] = v
				}
			}
			a := &App{store: st, operations: testOperationJournal(t)}
			a.settingsCheck = &preflight.Service{Store: st, Run: func(context.Context, util.UUID, string) (string, error) {
				return "auth:\n  type: http\n  http:\n    url: http://localhost/auth\n", nil
			}}
			request := func(method string) *httptest.ResponseRecorder {
				data, _ := json.Marshal(body)
				w := httptest.NewRecorder()
				r := operationTestRequest(httptest.NewRequest(method, "/", bytes.NewReader(data)))
				if kind == model.NodeTypeNativeHy2 {
					a.hysteriaSettings(w, r, node.ID)
				} else {
					a.amneziaSettings(w, r, node.ID)
				}
				return w
			}
			w := request("GET")
			if w.Code != 200 {
				t.Fatal(w.Code, w.Body.String())
			}
			var view map[string]any
			if err = json.Unmarshal(w.Body.Bytes(), &view); err != nil || view["network"] == nil {
				t.Fatal("network not returned", err)
			}
			w = request("POST")
			var report preflight.Report
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &report) != nil || !report.OK {
				t.Fatal("preflight", w.Code, w.Body.String())
			}
			if _, err := a.operations.ActiveOperation(context.Background(), node.ID); err != storageerrors.ErrNotFound {
				t.Fatal("preflight created operation", err)
			}
			w = request("PUT")
			if w.Code != 202 {
				t.Fatal(w.Code, w.Body.String())
			}
			op, err := a.operations.ActiveOperation(context.Background(), node.ID)
			if err != nil || op.CurrentStep != operations.SettingsCheck {
				t.Fatal(op, err)
			}
			if kind == model.NodeTypeNativeHy2 {
				c, _ := st.GetHysteria2NodeConfig(node.ID)
				if c.EndpointHost != "old.example.com" {
					t.Fatal("premature publish")
				}
			} else {
				c, _ := st.GetAmneziaWGNodeConfig(node.ID)
				if c.EndpointHost != "old.example.com" || c.OutgoingIPv6 {
					t.Fatal("premature publish")
				}
			}
			network.OutgoingIPv6 = "invalid"
			w = request("PUT")
			if w.Code != 400 {
				t.Fatal("invalid mode", w.Code)
			}
		})
	}
}
