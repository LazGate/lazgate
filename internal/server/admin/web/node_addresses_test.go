package web

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"testing"

	hyconfig "laz/internal/common/protocol/hysteria/config"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

func TestAddressChangeAPI(t *testing.T) {
	for _, kind := range []model.NodeType{model.NodeTypeNativeHy2, model.NodeTypeNativeAmneziaWG} {
		t.Run(string(kind), func(t *testing.T) {
			ctx := context.Background()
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
			if err = st.SaveDDNS(ctx, e, true); err != nil {
				t.Fatal(err)
			}
			host := "same.harbor.v6.rocks"
			if kind == model.NodeTypeNativeHy2 {
				data, _ := json.Marshal(hyconfig.Defaults())
				_, err = st.CreateHysteria2NodeConfig(model.Hysteria2NodeConfig{NodeID: node.ID, EndpointHost: host, EndpointPort: 443, SettingsJSON: string(data)})
			} else {
				_, err = st.CreateAmneziaWGNodeConfig(model.AmneziaWGNodeConfig{NodeID: node.ID, EndpointHost: host, ServerPrivateKey: "private", ServerPublicKey: "public", HeaderProtectionKey: base64.StdEncoding.EncodeToString(make([]byte, 32)), S1: 12, S2: 12, S3: 12, S4: 12, H1: "1", H2: "2", H3: "3", H4: "4"})
			}
			if err != nil {
				t.Fatal(err)
			}
			prefs := provisioning.NetworkSettings{OutgoingIPv6: provisioning.IPv6Auto, DDNS: &ddns.Installation{EntryID: e.ID, Subdomain: "same", IPMode: "dual", IPv4: "auto", IPv6: "auto"}}
			var networkStore provisioning.NetworkSettingsStore = st
			var hostStore ddns.HostStore = st
			if err = networkStore.SaveNodeNetworkSettings(ctx, node.ID, &prefs); err != nil {
				t.Fatal(err)
			}
			owned := ddns.Host{Name: host, EntryID: e.ID, NodeID: node.ID, IPv4: "8.8.8.8", IPv6: "2001:4860:4860::8888"}
			if _, err = hostStore.ReserveDDNSHost(ctx, owned); err != nil {
				t.Fatal(err)
			}
			if err = hostStore.ReadyDDNSHost(ctx, owned); err != nil {
				t.Fatal(err)
			}
			a := &App{store: st, operations: testOperationJournal(t)}
			request := func(method, body string) *httptest.ResponseRecorder {
				w := httptest.NewRecorder()
				r := operationTestRequest(httptest.NewRequest(method, "/", bytes.NewBufferString(body)))
				a.nodeAddresses(w, r, node.ID)
				return w
			}
			w := request("GET", "")
			if w.Code != 200 {
				t.Fatal(w.Code, w.Body.String())
			}
			var view map[string]any
			if err = json.Unmarshal(w.Body.Bytes(), &view); err != nil {
				t.Fatal(err)
			}
			if view["ip_mode"] != "dual" || view["outgoing_ipv6"] != "auto" || view["endpoint"] != host || view["ipv4"] != "8.8.8.8" || view["settings"] != nil || view["network"] != nil {
				t.Fatal(view)
			}
			for _, body := range []string{`{"ipv4":"192.168.1.1","ipv6":"auto"}`, `{"ipv4":"auto","ipv6":"auto","outgoing_ipv6":"off"}`, `{"ipv4":"auto","ipv6":""}`} {
				w = request("POST", body)
				if w.Code != 400 {
					t.Fatal(w.Code, w.Body.String())
				}
			}
			w = request("POST", `{"ipv4":"1.1.1.1","ipv6":"auto"}`)
			if w.Code != 202 {
				t.Fatal(w.Code, w.Body.String())
			}
			op, err := a.operations.ActiveOperation(ctx, node.ID)
			if err != nil || op.CurrentStep != operations.SettingsNetwork || op.Kind != map[model.NodeType]string{model.NodeTypeNativeHy2: "hysteria2.addresses.update", model.NodeTypeNativeAmneziaWG: "amneziawg.addresses.update"}[kind] {
				t.Fatal(op, err)
			}
			saved, err := networkStore.GetNodeNetworkSettings(ctx, node.ID)
			if err != nil || saved.DDNS.IPv4 != "auto" || saved.OutgoingIPv6 != provisioning.IPv6Auto {
				t.Fatal("premature preferences write", saved, err)
			}
			current, err := a.networkDNS().Current(ctx, node.ID, host)
			if err != nil || current.IPv4 != "8.8.8.8" {
				t.Fatal("premature DNS write", current, err)
			}
			w = request("POST", `{"ipv4":"auto","ipv6":"auto"}`)
			if w.Code != 409 {
				t.Fatal("concurrent operation accepted", w.Code)
			}
		})
	}
}
