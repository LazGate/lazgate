package operations

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	"testing"
	"time"
)

func TestReinstallationStopsAtFailedAccessAndResumesOnlyRemainingWork(t *testing.T) {
	key, _, err := provisioning.GenerateSSHKey()
	if err != nil {
		t.Fatal(err)
	}
	id, node := util.New(), util.New()
	p := Reinstallation{OperationID: id, NodeID: node, Kind: "hysteria2.install", ReplacementID: util.New(), Target: InstallationCleanupTarget{Node: model.Node{ID: node}, Instance: model.NodeInstance{Host: "192.0.2.1", SSHUser: "lazgate-hysteria-agent", SSHKey: key}, InstallationID: util.New()}, Access: provisioning.SSHConfig{Host: "192.0.2.1", User: "root", Password: "bootstrap"}, Inner: queue.Message{ID: util.New(), Type: "hysteria.install.write_config", Payload: []byte(`{"state":{"input":{}}}`)}}
	connections, cleaned, installed := 0, 0, 0
	failVerify := true
	h := ReinstallationHandler{Run: func(ctx context.Context, a provisioning.SSHConfig, script string) error {
		connections++
		if failVerify && connections == 3 {
			return errors.New("new connection failed")
		}
		return nil
	}, Cleanup: func(ctx context.Context, target InstallationCleanupTarget) error {
		cleaned++
		r := provisioning.ReinstallationFromContext(ctx)
		if r.Previous != p.Target.InstallationID || r.Next != p.ReplacementID {
			t.Fatal("missing retained-access intent")
		}
		return nil
	}, Dispatch: func(ctx context.Context, m queue.Message) (Result, error) {
		installed++
		return Result{Status: queue.StatusApplied}, nil
	}}
	m := p.Message(ReinstallAccess)
	r, err := h.Handle(context.Background(), m)
	if err != nil || len(r.Next) != 1 {
		t.Fatal(r, err)
	}
	r, err = h.Handle(context.Background(), r.Next[0])
	if err != nil || len(r.Next) != 1 {
		t.Fatal(r, err)
	}
	verify := r.Next[0]
	r, err = h.Handle(context.Background(), verify)
	if err != nil || r.Status != queue.StatusFailed || cleaned != 1 || installed != 0 {
		t.Fatal(r, err, cleaned, installed)
	}
	// Recreate the handler's input as after a process restart.
	retry, err := PrepareContinuation("hysteria2.reinstall", verify, util.New(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	failVerify = false
	r, err = h.Handle(context.Background(), retry)
	if err != nil || len(r.Next) != 1 {
		t.Fatal(r, err)
	}
	r, err = h.Handle(context.Background(), r.Next[0])
	if err != nil || r.Status != queue.StatusApplied || cleaned != 1 || installed != 1 {
		t.Fatal(r, err, cleaned, installed)
	}
}
func TestReinstallationContinuationRenewsNestedExecutorAttempt(t *testing.T) {
	p := Reinstallation{Kind: "amneziawg.install", Inner: queue.Message{ID: util.New(), Type: "awg.install.poll", Payload: []byte(`{"state":{"runs":99,"deadline":"2000-01-01T00:00:00Z"}}`)}}
	attempt := util.New()
	m, err := PrepareContinuation("amneziawg.reinstall", p.Message(ReinstallPrefix+p.Inner.Type), attempt, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var got Reinstallation
	if err = json.Unmarshal(m.Payload, &got); err != nil {
		t.Fatal(err)
	}
	if got.RetryID != attempt || got.Inner.Type != "awg.install.launch" {
		t.Fatal(got)
	}
}

type refreshedReinstallStore struct {
	provisioning.NodeSSHStore
	instance model.NodeInstance
	agent    model.AgentInstallation
}

func (s refreshedReinstallStore) GetNode(id util.UUID) (model.Node, error) {
	return model.Node{ID: id}, nil
}
func (s refreshedReinstallStore) GetActiveNodeInstance(util.UUID) (model.NodeInstance, error) {
	return s.instance, nil
}
func (s refreshedReinstallStore) GetActiveAgentInstallation(util.UUID) (model.AgentInstallation, error) {
	return s.agent, nil
}
func TestReinstallationBothAccessConnectionsUseCurrentPort(t *testing.T) {
	key, _, err := provisioning.GenerateSSHKey()
	if err != nil {
		t.Fatal(err)
	}
	node, instance, installation := util.New(), util.New(), util.New()
	old := model.NodeInstance{ID: instance, NodeID: node, Host: "192.0.2.1", SSHPort: 22, SSHUser: "lazgate-hysteria-agent", SSHKey: key}
	current := old
	current.SSHPort = 2222
	p := Reinstallation{OperationID: util.New(), NodeID: node, Kind: "hysteria2.install", ReplacementID: util.New(), Target: InstallationCleanupTarget{Node: model.Node{ID: node}, Instance: old, InstallationID: installation}, Access: provisioning.SSHConfig{Host: old.Host, Port: 22, User: old.SSHUser, PrivateKey: key}, Inner: queue.Message{ID: util.New(), Type: "hysteria.install.bootstrap", Payload: []byte(`{}`)}}
	calls := 0
	h := ReinstallationHandler{Store: refreshedReinstallStore{instance: current, agent: model.AgentInstallation{ID: installation, NodeInstanceID: instance}}, Run: func(_ context.Context, a provisioning.SSHConfig, _ string) error {
		calls++
		if a.Port != 2222 {
			t.Fatalf("stale port %d", a.Port)
		}
		return nil
	}}
	result, err := h.Handle(context.Background(), p.Message(ReinstallAccess))
	if err != nil || len(result.Next) != 1 || calls != 2 {
		t.Fatal(result, err, calls)
	}
	var next Reinstallation
	json.Unmarshal(result.Next[0].Payload, &next)
	if next.Target.Instance.SSHPort != 2222 || next.Access.Port != 2222 {
		t.Fatal("stale persisted access")
	}
}

func TestReinstallationRefreshesBothSSHKeys(t *testing.T) {
	private, public, err := provisioning.GenerateSSHKey()
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`{"input":{},"private_key":"old","public_key":"old"}`, `{"input":{},"identity":{"private_key":"old","public_key":"old"}}`} {
		m, err := reinstallationAccess(queue.Message{Type: "fixture", Payload: []byte(raw)}, provisioning.SSHConfig{PrivateKey: private})
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		json.Unmarshal(m.Payload, &fields)
		if v, ok := fields["identity"]; ok {
			json.Unmarshal(v, &fields)
		}
		var got string
		json.Unmarshal(fields["public_key"], &got)
		if got != public {
			t.Fatal("stale public SSH key")
		}
	}
}
