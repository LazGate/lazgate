package store

import (
	"errors"
	"laz/internal/common/util"
	service "laz/internal/server/agent/cascade"
	"laz/internal/server/agent/common/cascade"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/connections"
	"laz/internal/server/common/model"
	"testing"
)

func TestVPNRemovalSharedAndLastParticipant(t *testing.T) {
	ctx := t.Context()
	s := openTargetSQLite(t)
	svc := service.Service{Store: s, Connections: connections.New(s, nil)}
	host := util.New()
	create := func(name string, typ model.NodeType, hostID util.UUID) (model.Node, model.AgentInstallation) {
		n, _, a, e := s.CreateNodeWithInstanceAndAgentInstallation(model.Node{Name: name, Type: typ}, model.NodeInstance{Host: name}, model.AgentInstallation{AgentType: "amneziawg", CertificateFingerprintSHA256: testHash(name)})
		if e != nil {
			t.Fatal(e)
		}
		if e = s.SaveCascadeHost(ctx, n.ID, hostID, "012345678901234567890123456789ab"); e != nil {
			t.Fatal(e)
		}
		return n, a
	}
	first, a := create("first", model.NodeTypeNativeAmneziaWG, host)
	second, b := create("second", model.NodeTypeNativeMasque, host)
	exit, x := create("exit", model.NodeTypeNativeAmneziaWG, util.New())
	state := func() cascade.State {
		v, e := s.CascadeState(ctx)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	for _, n := range []model.Node{first, second} {
		p, e := state().Attach(n.ID, exit.ID, cascade.Policy{Default: cascade.Tunnel}, nil)
		if e != nil {
			t.Fatal(e)
		}
		if e = s.PublishCascade(ctx, p); e != nil {
			t.Fatal(e)
		}
	}
	l := state().Links[0]
	if _, e := s.EnsureCascadeUser(ctx, l.UserID); e != nil {
		t.Fatal(e)
	}
	add := func(id, node, user util.UUID) {
		_, e := s.exec(`insert into connections(id,user_id,node_id,name,protocol,desired_status,applied_status,desired_version_ms,applied_version_ms,created_at,updated_at) values(?,?,?,'test','amneziawg','active','active',1,1,?,?)`, id, user, node, ts(now()), ts(now()))
		if e != nil {
			t.Fatal(e)
		}
	}
	add(l.ConnectionID, exit.ID, l.UserID)
	local := util.New()
	owner, e := s.EnsureCascadeUser(ctx, util.New())
	if e != nil {
		t.Fatal(e)
	}
	add(local, first.ID, owner.ID)
	if e = svc.CheckRemoval(ctx, exit.ID, x.ID, cascade.Removal{}); e == nil {
		t.Fatal("exit accepted")
	}
	p, e := state().PlanRemoval(first.ID)
	if e != nil || p.Last {
		t.Fatal(p, e)
	}
	if e = svc.CheckRemoval(ctx, first.ID, b.ID, p); e == nil {
		t.Fatal("stale installation accepted")
	}
	if e = svc.FinishRemoval(ctx, first.ID, a.ID, p); e != nil {
		t.Fatal(e)
	}
	if e = svc.FinishRemoval(ctx, first.ID, a.ID, p); e != nil {
		t.Fatal("retry", e)
	}
	if n, e := s.GetNode(first.ID); e != nil || n.Status != model.StatusDeleted {
		t.Fatal(n, e)
	}
	if _, e := s.GetActiveNodeInstance(first.ID); e == nil {
		t.Fatal("active instance")
	}
	if _, e := s.LookupActiveAgentInstallation(a.CertificateFingerprintSHA256); e == nil {
		t.Fatal("active agent")
	}
	if c, e := s.GetConnection(local); e != nil || c.DesiredStatus != "deleted" || c.AppliedStatus != "deleted" {
		t.Fatal(c, e)
	}
	if c, e := s.GetConnection(l.ConnectionID); e != nil || c.DesiredStatus != "active" {
		t.Fatal(c, e)
	}
	if len(state().Memberships) != 1 {
		t.Fatal("shared membership lost")
	}
	if e = svc.CheckRemoval(ctx, second.ID, b.ID, p); e == nil {
		t.Fatal("stale plan accepted")
	}
	p, e = state().PlanRemoval(second.ID)
	if e != nil || !p.Last {
		t.Fatal(p, e)
	}
	if e = svc.FinishRemoval(ctx, second.ID, b.ID, p); !errors.Is(e, operations.ErrCascadePending) {
		t.Fatal(e)
	}
	if len(state().Links) != 1 {
		t.Fatal("removed before confirmation")
	}
	c, e := s.GetConnection(l.ConnectionID)
	if e != nil || c.DesiredStatus != "deleted" {
		t.Fatal(c, e)
	}
	if _, e = s.FinalizeConnectionsForAuthSnapshot(exit.ID, l.UserID, c.DesiredVersionMS); e != nil {
		t.Fatal(e)
	}
	if e = svc.FinishRemoval(ctx, second.ID, b.ID, p); e != nil {
		t.Fatal(e)
	}
	if len(state().Links) != 0 || len(state().Memberships) != 0 {
		t.Fatal("orphaned link")
	}
	if u, e := s.GetUser(l.UserID); e != nil || u.Status != "deleted" {
		t.Fatal(u, e)
	}
	if n, e := s.GetNode(exit.ID); e != nil || n.Status != model.StatusActive {
		t.Fatal(n, e)
	}
}
