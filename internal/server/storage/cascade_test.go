package store

import (
	"context"
	"testing"

	"laz/internal/common/util"
	"laz/internal/server/agent/common/cascade"
	"laz/internal/server/common/model"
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
