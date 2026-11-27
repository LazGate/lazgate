package preflight

import (
	"context"
	"encoding/json"
	masqueconfig "laz/internal/common/protocol/masque/config"
	"laz/internal/common/util"
	domain "laz/internal/server/agent/common/cascade"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
	"strings"
	"testing"
)

func TestCascadeCheckIsReadOnlyForAllProtocols(t *testing.T) {
	for _, kind := range []model.NodeType{model.NodeTypeNativeHy2, model.NodeTypeNativeAmneziaWG, model.NodeTypeNativeMasque} {
		t.Run(string(kind), func(t *testing.T) {
			st, err := store.OpenSQLite(t.TempDir() + "/db")
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			exitKind := model.NodeTypeNativeAmneziaWG
			if kind == model.NodeTypeNativeHy2 {
				exitKind = kind
			}
			source, err := st.CreateNode(model.Node{Name: "entry", Type: kind})
			if err != nil {
				t.Fatal(err)
			}
			exit, err := st.CreateNode(model.Node{Name: "exit", Type: exitKind})
			if err != nil {
				t.Fatal(err)
			}
			if kind == model.NodeTypeNativeAmneziaWG {
				_, err = st.CreateAmneziaWGNodeConfig(model.AmneziaWGNodeConfig{NodeID: source.ID, ClientIPv4CIDR: "10.8.1.0/24"})
				if err != nil {
					t.Fatal(err)
				}
			}
			if kind == model.NodeTypeNativeMasque {
				cfg := masqueconfig.Defaults()
				raw, _ := json.Marshal(cfg)
				_, err = st.CreateMasqueNodeConfig(model.MasqueNodeConfig{NodeID: source.ID, SettingsJSON: string(raw)})
				if err != nil {
					t.Fatal(err)
				}
			}
			if exitKind == model.NodeTypeNativeAmneziaWG {
				_, err = st.CreateAmneziaWGNodeConfig(model.AmneziaWGNodeConfig{NodeID: exit.ID, ClientIPv4CIDR: "10.20.0.0/24"})
				if err != nil {
					t.Fatal(err)
				}
			}
			state, _ := st.CascadeState(context.Background())
			before, _ := json.Marshal(state)
			svc := Service{Store: st, Run: func(_ context.Context, id util.UUID, script string) (string, error) {
				if strings.Contains(script, "mkdir") || strings.Contains(script, "install -d") || strings.Contains(script, "> ") {
					t.Fatal("mutating check", script)
				}
				return id.String(), nil
			}}
			report := svc.CheckCascade(context.Background(), source.ID, exit.ID, domain.Policy{Default: domain.Tunnel})
			if !report.OK {
				t.Fatalf("%+v", report)
			}
			state, _ = st.CascadeState(context.Background())
			after, _ := json.Marshal(state)
			if string(before) != string(after) {
				t.Fatal("preflight mutated cascade state")
			}
		})
	}
}
