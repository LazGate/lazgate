package store

import (
	"context"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	"testing"
)

func TestNetworkPreferencesCommitWithVPNSettings(t *testing.T) {
	st, err := OpenSQLite(t.TempDir() + "/db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	for _, kind := range []model.NodeType{model.NodeTypeNativeHy2, model.NodeTypeNativeAmneziaWG} {
		t.Run(string(kind), func(t *testing.T) {
			node, err := st.CreateNode(model.Node{Name: string(kind), Type: kind})
			if err != nil {
				t.Fatal(err)
			}
			previous := &provisioning.NetworkSettings{OutgoingIPv6: provisioning.IPv6Off}
			next := &provisioning.NetworkSettings{OutgoingIPv6: provisioning.IPv6Auto}
			if err = st.SaveNodeNetworkSettings(ctx, node.ID, previous); err != nil {
				t.Fatal(err)
			}
			var update func(int64) error
			var version int64
			if kind == model.NodeTypeNativeHy2 {
				c, e := st.CreateHysteria2NodeConfig(model.Hysteria2NodeConfig{NodeID: node.ID, EndpointHost: "old.example.com"})
				if e != nil {
					t.Fatal(e)
				}
				version = c.ConfigVersionMS
				c.ConfigVersionMS++
				c.EndpointHost = "new.example.com"
				update = func(expected int64) error { return st.UpdateHysteria2NodeConfig(c, expected, nil, next) }
			} else {
				c, e := st.CreateAmneziaWGNodeConfig(model.AmneziaWGNodeConfig{NodeID: node.ID, EndpointHost: "old.example.com"})
				if e != nil {
					t.Fatal(e)
				}
				version = c.ConfigVersionMS
				c.ConfigVersionMS++
				c.EndpointHost = "new.example.com"
				update = func(expected int64) error { return st.UpdateAmneziaWGNodeConfig(c, expected, nil, next) }
			}
			if err = update(version + 100); err == nil {
				t.Fatal("expected rejected update")
			}
			value, err := st.GetNodeNetworkSettings(ctx, node.ID)
			if err != nil || value.OutgoingIPv6 != provisioning.IPv6Off {
				t.Fatal("preferences changed without config", value, err)
			}
			if err = update(version); err != nil {
				t.Fatal(err)
			}
			value, err = st.GetNodeNetworkSettings(ctx, node.ID)
			if err != nil || value.OutgoingIPv6 != provisioning.IPv6Auto {
				t.Fatal(value, err)
			}
		})
	}
}
