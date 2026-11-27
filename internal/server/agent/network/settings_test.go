package network

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"laz/internal/common/networkprobe"
	hy2config "laz/internal/common/protocol/hysteria/config"
	"laz/internal/common/util"
	agentamnezia "laz/internal/server/agent/amnezia"
	agenthysteria "laz/internal/server/agent/hysteria"
	agentmasque "laz/internal/server/agent/masque"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
	"strings"
	"testing"
)

func TestMasqueOutgoingIPv6UsesCommonInspection(t *testing.T) {
	for _, mode := range []provisioning.OutgoingIPv6Mode{provisioning.IPv6Off, provisioning.IPv6On, provisioning.IPv6Auto} {
		for _, available := range []bool{false, true} {
			calls := 0
			s := Settings{ConfigureNetwork: operations.NewSettingsUpdateHandler(agentmasque.SettingsOperation{}).ConfigureNetwork, Inspect: func(_ context.Context, _ util.UUID, kind model.NodeType, check bool) (networkprobe.Result, error) {
				calls++
				if kind != model.NodeTypeNativeMasque || !check {
					t.Fatal("incorrect inspection")
				}
				return networkprobe.Result{OutgoingIPv6: available}, nil
			}}
			p := operations.SettingsUpdate{NodeID: util.New(), Masque: &model.MasqueNodeConfig{}, Network: &provisioning.NetworkSettings{OutgoingIPv6: mode}}
			reason, err := s.Prepare(context.Background(), &p)
			if err != nil || reason != "" {
				t.Fatal(reason, err)
			}
			want := mode == provisioning.IPv6On || mode == provisioning.IPv6Auto && available
			if p.Masque.OutgoingIPv6 != want || (calls == 1) != (mode == provisioning.IPv6Auto) {
				t.Fatal("incorrect IPv6 policy", mode, available, calls)
			}
		}
	}
}

func TestPrepareNetworkForBothProtocols(t *testing.T) {
	configure := operations.NewSettingsUpdateHandler(agentamnezia.SettingsOperation{}, agenthysteria.SettingsOperation{}).ConfigureNetwork
	ctx := context.Background()
	st, err := store.OpenSQLite(t.TempDir() + "/db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	node, err := st.CreateNode(model.Node{Name: "awg", Type: model.NodeTypeNativeAmneziaWG})
	if err != nil {
		t.Fatal(err)
	}
	awg, err := st.CreateAmneziaWGNodeConfig(model.AmneziaWGNodeConfig{NodeID: node.ID, EndpointHost: "vpn.example.com", EndpointPort: 51820, ServerPrivateKey: "private", ServerPublicKey: "public", HeaderProtectionKey: base64.StdEncoding.EncodeToString(make([]byte, 32)), JC: 4, JMin: 40, JMax: 70, S1: 12, S2: 12, S3: 12, S4: 12, H1: "1", H2: "2", H3: "3", H4: "4"})
	if err != nil {
		t.Fatal(err)
	}
	awg.ClientRouteAllowedIPs = "0.0.0.0/0, ::/0"
	raw, _ := json.Marshal(hy2config.Defaults())
	hy := model.Hysteria2NodeConfig{NodeID: util.New(), SettingsJSON: string(raw)}
	for _, isAWG := range []bool{false, true} {
		for _, mode := range []provisioning.OutgoingIPv6Mode{provisioning.IPv6Off, provisioning.IPv6On, provisioning.IPv6Auto} {
			for _, available := range []bool{false, true} {
				calls := 0
				s := Settings{ConfigureNetwork: configure, Inspect: func(_ context.Context, _ util.UUID, actual model.NodeType, _ bool) (networkprobe.Result, error) {
					calls++
					if (actual == model.NodeTypeNativeAmneziaWG) != isAWG {
						t.Fatal("wrong protocol")
					}
					return networkprobe.Result{OutgoingIPv6: available, Inventory: json.RawMessage(`[{"operstate":"UP","addr_info":[{"scope":"global","local":"8.8.8.8"}]}]`)}, nil
				}}
				p := operations.SettingsUpdate{NodeID: node.ID, Network: &provisioning.NetworkSettings{OutgoingIPv6: mode}}
				if isAWG {
					c := awg
					p.Amnezia = &c
				} else {
					c := hy
					p.Hysteria = &c
				}
				reason, err := s.Prepare(ctx, &p)
				if reason != "" || err != nil {
					t.Fatal(reason, err)
				}
				want := mode == provisioning.IPv6On || mode == provisioning.IPv6Auto && available
				if isAWG {
					if p.Amnezia.OutgoingIPv6 != want || strings.Contains(p.Amnezia.ClientRouteAllowedIPs, "::/0") != want {
						t.Fatal("wrong AWG policy", p.Amnezia)
					}
				} else {
					c, err := hy2config.Decode(p.Hysteria.SettingsJSON)
					if err != nil {
						t.Fatal(err)
					}
					if (c.Outbounds[0].Mode == "auto") != want {
						t.Fatal(c.Outbounds)
					}
				}
				if (calls == 1) != (mode == provisioning.IPv6Auto) {
					t.Fatal("explicit mode was probed")
				}
			}
		}
	}
	s := Settings{ConfigureNetwork: configure, Inspect: func(context.Context, util.UUID, model.NodeType, bool) (networkprobe.Result, error) {
		return networkprobe.Result{Inventory: json.RawMessage(`[]`)}, nil
	}}
	p := operations.SettingsUpdate{NodeID: node.ID, Amnezia: &awg, Network: &provisioning.NetworkSettings{OutgoingIPv6: provisioning.IPv6On, DDNS: &ddns.Installation{EntryID: util.New(), Subdomain: "silver", IPMode: "v4", IPv4: "auto"}}}
	if reason, err := s.Prepare(ctx, &p); err != nil || !strings.Contains(reason, "IPv4") {
		t.Fatal("missing public address accepted", reason, err)
	}
	p.Network.DDNS = nil
	p.Amnezia.MTU = 1200
	if reason, err := s.Prepare(ctx, &p); err != nil || reason == "" {
		t.Fatal("IPv6 MTU accepted", reason, err)
	}
}
