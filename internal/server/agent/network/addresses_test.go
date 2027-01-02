package network

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"laz/internal/common/networkprobe"
	hyconfig "laz/internal/common/protocol/hysteria/config"
	"laz/internal/common/util"
	agentamnezia "laz/internal/server/agent/amnezia"
	agenthysteria "laz/internal/server/agent/hysteria"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

func TestAddressChangeBothProtocols(t *testing.T) {
	st, err := store.OpenSQLite(t.TempDir() + "/db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	node, err := st.CreateNode(model.Node{Name: "test", Type: model.NodeTypeNativeAmneziaWG})
	if err != nil {
		t.Fatal(err)
	}
	awg, err := st.CreateAmneziaWGNodeConfig(model.AmneziaWGNodeConfig{NodeID: node.ID, EndpointHost: "8.8.8.8", ServerPrivateKey: "private", ServerPublicKey: "public", HeaderProtectionKey: base64.StdEncoding.EncodeToString(make([]byte, 32)), S1: 12, S2: 12, S3: 12, S4: 12, H1: "1", H2: "2", H3: "3", H4: "4"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(hyconfig.Defaults())
	configure := operations.NewSettingsUpdateHandler(agentamnezia.SettingsOperation{}, agenthysteria.SettingsOperation{}).ConfigureNetwork
	for _, isAWG := range []bool{true, false} {
		for _, automaticAddress := range []bool{true, false} {
			for _, mode := range []provisioning.OutgoingIPv6Mode{provisioning.IPv6Auto, provisioning.IPv6On, provisioning.IPv6Off} {
				for _, available := range []bool{true, false} {
					endpoint := "h2.8-8-8-8.sslip.io"
					if isAWG {
						endpoint = "8.8.8.8"
					}
					p := operations.SettingsUpdate{NodeID: node.ID, Network: &provisioning.NetworkSettings{OutgoingIPv6: mode}, AddressChange: &operations.AddressChange{Endpoint: endpoint, IPMode: "v4", IPv4: "1.1.1.1"}}
					if automaticAddress {
						p.AddressChange.IPv4 = "auto"
					}
					if isAWG {
						c := awg
						c.OutgoingIPv6 = !available
						c.ClientRouteAllowedIPs = "0.0.0.0/0"
						if c.OutgoingIPv6 {
							c.ClientRouteAllowedIPs += ", ::/0"
						}
						p.Amnezia = &c
					} else {
						p.Hysteria = &model.Hysteria2NodeConfig{NodeID: node.ID, EndpointHost: endpoint, SettingsJSON: string(raw)}
					}
					calls := 0
					s := Settings{ConfigureNetwork: configure, Inspect: func(_ context.Context, _ util.UUID, protocol model.NodeType, probe bool) (networkprobe.Result, error) {
						calls++
						if (protocol == model.NodeTypeNativeAmneziaWG) != isAWG || probe != (mode == provisioning.IPv6Auto) {
							t.Fatal("incorrect probe mode")
						}
						return networkprobe.Result{OutgoingIPv6: available, Inventory: json.RawMessage(`[{"addr_info":[{"scope":"global","local":"1.1.1.1"}]}]`)}, nil
					}}
					reason, err := s.Prepare(context.Background(), &p)
					if err != nil || reason != "" {
						t.Fatal(reason, err)
					}
					if (calls == 1) != (automaticAddress || mode == provisioning.IPv6Auto) {
						t.Fatal("wrong inspection count", calls)
					}
					want := mode == provisioning.IPv6On || mode == provisioning.IPv6Auto && available
					if isAWG {
						if p.Amnezia.EndpointHost != "1.1.1.1" || p.Amnezia.OutgoingIPv6 != want || strings.Contains(p.Amnezia.ClientRouteAllowedIPs, "::/0") != want {
							t.Fatal("incorrect AWG result", p.Amnezia)
						}
					} else {
						cfg, e := hyconfig.Decode(p.Hysteria.SettingsJSON)
						if e != nil {
							t.Fatal(e)
						}
						if p.Hysteria.EndpointHost != "h2.1-1-1-1.sslip.io" || (cfg.Outbounds[0].Mode == "auto") != want {
							t.Fatal("incorrect Hysteria result", p.Hysteria)
						}
					}
					if p.Network.OutgoingIPv6 != mode || p.AddressChange.Resolved.IPv4 != "1.1.1.1" {
						t.Fatal("lost preferences")
					}
				}
			}
		}
	}
}

func TestAddressChangeDDNSAndFailedInspection(t *testing.T) {
	for _, failure := range []bool{false, true} {
		binding := &ddns.Installation{EntryID: util.New(), Subdomain: "same", IPMode: "dual", IPv4: "auto", IPv6: "2001:4860:4860::8888"}
		p := operations.SettingsUpdate{Network: &provisioning.NetworkSettings{OutgoingIPv6: provisioning.IPv6Auto, DDNS: binding}, AddressChange: &operations.AddressChange{Endpoint: "same.example.com", IPMode: "dual", IPv4: "auto", IPv6: binding.IPv6}}
		configured := false
		s := Settings{ConfigureNetwork: func(*operations.SettingsUpdate, bool) (string, error) { configured = true; return "", nil }, Inspect: func(context.Context, util.UUID, model.NodeType, bool) (networkprobe.Result, error) {
			if failure {
				return networkprobe.Result{}, errors.New("disconnected")
			}
			return networkprobe.Result{Inventory: json.RawMessage(`[{"addr_info":[{"scope":"global","local":"1.1.1.1"}]}]`)}, nil
		}}
		reason, err := s.Prepare(context.Background(), &p)
		if failure {
			if err == nil || configured || p.ResolvedDDNS != nil {
				t.Fatal("failed inspection applied")
			}
			continue
		}
		if err != nil || reason != "" || !configured || p.ResolvedDDNS.IPv4 != "1.1.1.1" || p.ResolvedDDNS.IPv6 != binding.IPv6 || p.ResolvedDDNS.Subdomain != "same" || binding.IPv4 != "auto" {
			t.Fatal(reason, err, p)
		}
	}
}

func TestAutomaticDomainOnlyInstallerNames(t *testing.T) {
	for host, want := range map[string]bool{"sh2.8-8-8-8.sslip.io": true, "sh2.8.8.8.8.sslip.io": false, "sh2.8-8-8-8.sslip.io.example.org": false, "h2.8-8-8-8.sslip.io": true, "vpn.example.com": false, "h2.999-1-1-1.sslip.io": false, "custom.8-8-8-8.sslip.io": false} {
		if AutomaticDomain(host) != want {
			t.Fatal(host)
		}
	}
}

func TestShoesAutomaticAddressChange(t *testing.T) {
	for endpoint, want := range map[string]string{"sh2.8-8-8-8.sslip.io": "sh2.1-1-1-1.sslip.io", "vpn.example.org": "vpn.example.org"} {
		p := operations.SettingsUpdate{Shoes: &model.Hysteria2NodeConfig{EndpointHost: endpoint}, Network: &provisioning.NetworkSettings{OutgoingIPv6: provisioning.IPv6Off}, AddressChange: &operations.AddressChange{Endpoint: endpoint, IPMode: "v4", IPv4: "1.1.1.1"}}
		s := Settings{ConfigureNetwork: func(*operations.SettingsUpdate, bool) (string, error) { return "", nil }}
		if reason, err := s.Prepare(t.Context(), &p); err != nil || reason != "" || p.Shoes.EndpointHost != want {
			t.Fatal(endpoint, p.Shoes.EndpointHost, reason, err)
		}
	}
}
