package store

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"

	"laz/internal/common/util"
	"laz/internal/server/agent/common/cascade"
	"laz/internal/server/common/model"
	"laz/internal/server/subscriptions"
)

func TestCascadePersistenceSharesLinkWithoutImplicitMembership(t *testing.T) {
	s := openTargetSQLite(t)
	ctx := context.Background()
	a := mustCreateNode(t, s, model.NodeTypeNativeAmneziaWG, "a")
	m := mustCreateNode(t, s, model.NodeTypeNativeMasque, "m")
	b := mustCreateNode(t, s, model.NodeTypeNativeAmneziaWG, "b")
	host := util.New()
	for _, n := range []model.Node{a, m, b} {
		h := host
		if n.ID == b.ID {
			h = util.New()
		}
		if err := s.SaveCascadeHost(ctx, n.ID, h, "012345678901234567890123456789ab"); err != nil {
			t.Fatal(err)
		}
	}
	state, err := s.CascadeState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p, err := state.Attach(a.ID, b.ID, cascade.Policy{Default: cascade.Tunnel}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.PublishCascade(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err = s.PublishCascade(ctx, p); err != nil {
		t.Fatal("publication must be idempotent", err)
	}
	state, err = s.CascadeState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Links) != 1 || len(state.Memberships) != 1 {
		t.Fatalf("unexpected implicit membership: %+v", state)
	}
	q, err := state.Attach(m.ID, b.ID, cascade.Policy{Default: cascade.Direct}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if q.CreateLink || q.Link != p.Link {
		t.Fatal("credentials were not shared")
	}
	if err = s.PublishCascade(ctx, q); err != nil {
		t.Fatal(err)
	}
	if err = s.RemoveCascade(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	state, err = s.CascadeState(ctx)
	if err != nil || len(state.Links) != 1 || len(state.Memberships) != 1 {
		t.Fatal("removed other member", state, err)
	}
	if err = s.RemoveCascade(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	state, err = s.CascadeState(ctx)
	if err != nil || len(state.Links) != 0 || len(state.Memberships) != 0 {
		t.Fatal("orphan link", state, err)
	}
	if err = s.SaveCascadeHost(ctx, a.ID, host, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"); err == nil {
		t.Fatal("cloned identity accepted")
	}
}

func TestExportNamesFollowCurrentCascadeExit(t *testing.T) {
	s := openTargetSQLite(t)
	ctx := context.Background()
	ingress, err := s.CreateNode(model.Node{Name: "Ingress", Region: "DE", Type: model.NodeTypeNativeHy2})
	if err != nil {
		t.Fatal(err)
	}
	nodes := []model.Node{ingress}
	for _, region := range []string{"NL", "DE", "", "SU"} {
		exit, err := s.CreateNode(model.Node{Name: "Exit-" + region, Region: region, Type: model.NodeTypeNativeHy2})
		if err != nil {
			t.Fatal(err)
		}
		nodes = append(nodes, exit)
	}
	for i, node := range nodes {
		if err := s.SaveCascadeHost(ctx, node.ID, util.New(), fmt.Sprintf("%032x", i+1)); err != nil {
			t.Fatal(err)
		}
	}
	user := mustCreateUser(t, s, "cascade-export")
	if _, err := s.CreateHysteria2NodeConfig(model.Hysteria2NodeConfig{NodeID: ingress.ID, EndpointHost: "vpn.example", EndpointPort: 443}); err != nil {
		t.Fatal(err)
	}
	bundle, err := s.CreateConnectionBundle(model.ConnectionBundle{
		Connection:        model.Connection{UserID: user.ID, NodeID: ingress.ID, Name: "Phone", Protocol: model.ProtocolHysteria2},
		Hysteria2Material: &model.Hysteria2ConnectionMaterial{Password: "synthetic", PasswordHash: "hash"},
	})
	if err != nil {
		t.Fatal(err)
	}

	exporter := subscriptions.NewExporter(s)
	check := func(want string) {
		t.Helper()
		out, err := exporter.Build(user.ID, bundle.Connection.ID, "hy2-uri", "")
		if err != nil {
			t.Fatal(err)
		}
		uri, err := url.Parse(out.Body)
		if err != nil || uri.Fragment != want {
			t.Fatalf("URI fragment has wrong name, want %q: %v", want, err)
		}
		group, err := exporter.BuildGroup(user.ID, bundle.GroupID, "hysteria2", "sing-box-config", "all")
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Outbounds []struct {
				Tag       string
				Outbounds []string
			}
		}
		name := want + " · " + bundle.Connection.ID.String()[:8]
		if err := json.Unmarshal([]byte(group.Body), &doc); err != nil || len(doc.Outbounds) < 2 ||
			doc.Outbounds[0].Tag != name || !slices.Equal(doc.Outbounds[1].Outbounds, []string{name}) {
			t.Fatalf("group name or selector is inconsistent for %q: %v", want, err)
		}
		yamlGroup, err := exporter.BuildGroup(user.ID, bundle.GroupID, "hysteria2", "clash-mi-config", "all")
		if err != nil {
			t.Fatal(err)
		}
		var mihomo struct {
			Proxies   []struct{ Name string }      `yaml:"proxies"`
			Selectors []struct{ Proxies []string } `yaml:"proxy-groups"`
		}
		if err := yaml.Unmarshal([]byte(yamlGroup.Body), &mihomo); err != nil || len(mihomo.Proxies) != 1 ||
			mihomo.Proxies[0].Name != name || len(mihomo.Selectors) == 0 || !slices.Equal(mihomo.Selectors[0].Proxies, []string{name}) {
			t.Fatalf("YAML name or selector is inconsistent for %q: %v", want, err)
		}
	}
	check("Phone 🇩🇪 Ingress")
	for i, flags := range []string{"🇩🇪 → 🇳🇱", "🇩🇪 → 🇩🇪", "🇩🇪", "🇩🇪"} {
		state, err := s.CascadeState(ctx)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := state.Attach(ingress.ID, nodes[i+1].ID, cascade.Policy{Default: cascade.Tunnel}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.PublishCascade(ctx, plan); err != nil {
			t.Fatal(err)
		}
		check("Phone " + flags + " Ingress")
	}
	if got := subscriptions.ConfigName(model.Node{Region: "DD", Name: "Ingress"}, "Phone", "NL"); got != "Phone 🇳🇱 Ingress" {
		t.Fatalf("name with an unknown ingress country: %q", got)
	}
}
