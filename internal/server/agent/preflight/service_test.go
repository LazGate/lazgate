package preflight

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	hyconfig "laz/internal/common/protocol/hysteria/config"
	masqueconfig "laz/internal/common/protocol/masque/config"
	"laz/internal/common/util"
	"laz/internal/server/agent/common/cascade"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

func TestPreflightReadOnlyAllProtocols(t *testing.T) {
	for _, kind := range []model.NodeType{model.NodeTypeNativeHy2, model.NodeTypeNativeAmneziaWG, model.NodeTypeNativeMasque} {
		t.Run(string(kind), func(t *testing.T) {
			st, err := store.OpenSQLite(t.TempDir() + "/db")
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			node, err := st.CreateNode(model.Node{Name: "source", Type: kind})
			if err != nil {
				t.Fatal(err)
			}
			p := operations.SettingsUpdate{NodeID: node.ID, Network: &provisioning.NetworkSettings{OutgoingIPv6: provisioning.IPv6Auto}}
			switch kind {
			case model.NodeTypeNativeHy2:
				raw, _ := json.Marshal(hyconfig.Defaults())
				p.Hysteria = &model.Hysteria2NodeConfig{EndpointHost: "vpn.example.com", SettingsJSON: string(raw)}
			case model.NodeTypeNativeAmneziaWG:
				p.Amnezia = &model.AmneziaWGNodeConfig{}
			case model.NodeTypeNativeMasque:
				raw, _ := json.Marshal(masqueconfig.Defaults())
				p.Masque = &model.MasqueNodeConfig{SettingsJSON: string(raw)}
			}
			before, _ := json.Marshal(p)
			calls := 0
			svc := Service{Store: st, PrepareNetwork: func(_ context.Context, p *operations.SettingsUpdate) (string, error) {
				p.Network.OutgoingIPv6 = provisioning.IPv6On
				return "", nil
			}, Run: func(_ context.Context, id util.UUID, script string) (string, error) {
				calls++
				if id != node.ID {
					t.Fatal(id)
				}
				if strings.Contains(script, "restart") || strings.Contains(script, " > ") {
					t.Fatal("mutating script", script)
				}
				return "auth:\n  type: http\n  http:\n    url: http://localhost/auth\n", nil
			}}
			result := svc.Execute(context.Background(), p)
			if !result.OK || calls != 1 {
				t.Fatalf("%+v calls=%d", result, calls)
			}
			after, _ := json.Marshal(p)
			if string(before) != string(after) {
				t.Fatal("candidate mutated")
			}
			svc.Run = func(context.Context, util.UUID, string) (string, error) { return "", errors.New("SSH unavailable") }
			result = svc.Execute(context.Background(), p)
			if result.OK || !strings.Contains(result.Failure(), "SSH unavailable") {
				t.Fatalf("%+v", result)
			}
			svc.Inspect = func(context.Context, util.UUID, model.NodeType) error { return nil }
			svc.Run = func(context.Context, util.UUID, string) (string, error) {
				t.Fatal("ordinary edit required SSH")
				return "", nil
			}
			result = svc.Execute(context.Background(), p)
			if !result.OK {
				t.Fatalf("management connection: %+v", result)
			}
		})
	}
}

func TestExitCompatibilityAllowsCoordinatedPortChange(t *testing.T) {
	st, err := store.OpenSQLite(t.TempDir() + "/db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	n, err := st.CreateNode(model.Node{Name: "exit", Type: model.NodeTypeNativeHy2})
	if err != nil {
		t.Fatal(err)
	}
	before := model.Hysteria2NodeConfig{EndpointHost: "exit.example.com", EndpointPort: 443}
	after := before
	after.SettingsJSON = `{"speed_test":false}`
	p := operations.SettingsUpdate{NodeID: n.ID, Hysteria: &after, PreviousHysteria: &before}
	state := cascade.State{Links: []cascade.Link{{ExitNodeID: n.ID}}}
	s := Service{Store: st}
	if err = s.Compatibility(p, state); err != nil {
		t.Fatal(err)
	}
	after.EndpointPort = 8443
	if err = s.Compatibility(p, state); err != nil {
		t.Fatal(err)
	}
}
