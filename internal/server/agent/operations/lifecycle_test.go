package operations

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
	"testing"
	"time"
)

type missingLifecycleNode struct{ lifecycleMemory }

func (*missingLifecycleNode) GetNode(util.UUID) (model.Node, error) {
	return model.Node{}, storageerrors.ErrNotFound
}

func TestInstallationBeforeNodeRegistration(t *testing.T) {
	l := Lifecycle{Store: &missingLifecycleNode{}}
	for _, kind := range []string{"masque.install.addresses", "awg.install.prepare", "hysteria.install.connect", SettingsApply} {
		m := SettingsUpdate{NodeID: util.New()}.Message(kind)
		result, err := l.Guard(context.Background(), m)
		if kind == SettingsApply {
			if !errors.Is(err, storageerrors.ErrNotFound) {
				t.Fatal("missing existing node must fail", err)
			}
		} else if err != nil || result != nil {
			t.Fatal(kind, result, err)
		}
	}
}

func TestLifecycleExecutionPolicy(t *testing.T) {
	for _, kind := range []string{TypeNodeAuthRefresh, RestartVPN, ApplyAgentSettings, SettingsApply, CascadeApply} {
		for _, mode := range []model.Status{model.StatusActive, model.StatusMaintenance, model.StatusResuming} {
			t.Run(kind+"/"+string(mode), func(t *testing.T) {
				st := &lifecycleMemory{model.Node{ID: util.New(), Status: mode}}
				l := Lifecycle{Store: st}
				m := SettingsUpdate{NodeID: st.node.ID}.Message(kind)
				r, err := l.Guard(context.Background(), m)
				if err != nil {
					t.Fatal(err)
				}
				switch mode {
				case model.StatusActive:
					if r != nil {
						t.Fatal(r)
					}
				case model.StatusMaintenance:
					if kind == CascadeApply {
						if r != nil {
							t.Fatal(r)
						}
						return
					}
					if r == nil || r.Status != queue.StatusApplied || len(r.Next) != 0 || !r.RetryAt.IsZero() {
						t.Fatal(r)
					}
				case model.StatusResuming:
					if r == nil || r.RetryAt.IsZero() {
						t.Fatal(r)
					}
				}
			})
		}
	}
}

func TestResumeRetainsTemporarySSHAddressAcrossSteps(t *testing.T) {
	st := &lifecycleMemory{model.Node{ID: util.New(), Status: model.StatusResuming}}
	key := struct{}{}
	l := Lifecycle{Store: st, SSHContext: func(ctx context.Context, id util.UUID, host string) (context.Context, error) {
		if id != st.node.ID || host != "2001:db8::1" {
			t.Fatal(id, host)
		}
		return context.WithValue(ctx, key, true), nil
	}, Inspect: func(ctx context.Context, _ model.Node) error {
		if ctx.Value(key) != true {
			t.Fatal("missing SSH context")
		}
		return nil
	}}
	p := SettingsUpdate{NodeID: st.node.ID, OperationID: util.New(), TemporarySSHIP: "2001:db8::1", Resuming: true}
	r, err := l.Handle(context.Background(), p.Message(ResumeConnect))
	if err != nil || len(r.Next) != 1 {
		t.Fatal(r, err)
	}
	var next SettingsUpdate
	if err = json.Unmarshal(r.Next[0].Payload, &next); err != nil || next.TemporarySSHIP != p.TemporarySSHIP {
		t.Fatal(next, err)
	}
}

func TestResumeConnectionWaitRemainsPending(t *testing.T) {
	st := &lifecycleMemory{model.Node{ID: util.New(), Status: model.StatusResuming}}
	l := Lifecycle{Store: st, Inspect: func(context.Context, model.Node) error { return errors.New("reconnecting") }}
	m := SettingsUpdate{NodeID: st.node.ID, OperationID: util.New()}.Message(ResumeConnect)
	m.CreatedAt = time.Now()
	r, err := l.Handle(context.Background(), m)
	if err != nil || r.Status != queue.StatusPending || r.RetryAt.IsZero() || len(r.Next) != 0 || st.node.Status != model.StatusResuming {
		t.Fatal(r, err)
	}
}

type lifecycleMemory struct{ node model.Node }

func (s *lifecycleMemory) GetNode(util.UUID) (model.Node, error) { return s.node, nil }
func (s *lifecycleMemory) ListNodes() []model.Node               { return []model.Node{s.node} }
func (s *lifecycleMemory) TransitionNodeStatus(_ util.UUID, from, to model.Status) error {
	if s.node.Status != from {
		return errors.New("conflict")
	}
	s.node.Status = to
	return nil
}

func TestResumeFullSequenceAndNoRollback(t *testing.T) {
	for _, failure := range append([]string{""}, ResumeSteps...) {
		t.Run("failure="+failure, func(t *testing.T) {
			st := &lifecycleMemory{model.Node{ID: util.New(), Name: "vpn", Status: model.StatusResuming}}
			disconnected := 0
			current := ""
			check := func() error {
				if current == failure {
					return errors.New("test failure")
				}
				return nil
			}
			l := &Lifecycle{Store: st, Disconnect: func(util.UUID) { disconnected++ }, Inspect: func(context.Context, model.Node) error { return check() }, Sync: func(context.Context, model.Node) error { return check() }, AgentSettings: func(context.Context, util.UUID, model.Node) error { return check() }, Cascade: func(context.Context, model.Node) error { return check() }, Settings: SettingsUpdateHandler{
				Prepare: func(context.Context, *SettingsUpdate) (string, error) { return "", check() }, DNS: func(context.Context, SettingsUpdate, bool) error { return check() }, WaitDNS: func(context.Context, SettingsUpdate) error { return check() },
				Apply: func(_ context.Context, _ util.UUID, _ SettingsUpdate, rollback bool) (string, error) {
					if rollback {
						t.Fatal("resume rolled back")
					}
					return "", check()
				}, Publish: func(SettingsUpdate) (string, error) { return "", check() },
			}}
			l.PrepareCascade = func(context.Context, model.Node) error { return check() }
			p := SettingsUpdate{NodeID: st.node.ID, OperationID: util.New(), Resuming: true}
			msg := p.Message(ResumeConnect)
			for i := 0; i < len(ResumeSteps); i++ {
				current = msg.Type
				msg.CreatedAt = time.Now().Add(-2 * time.Minute)
				r, err := l.Handle(context.Background(), msg)
				if err != nil {
					t.Fatal(err)
				}
				if current == failure {
					if r.Status != queue.StatusFailed || len(r.Next) != 0 || st.node.Status != model.StatusMaintenance || disconnected != 1 {
						t.Fatalf("%+v %+v", r, st)
					}
					return
				}
				if r.Status != queue.StatusApplied {
					t.Fatal(r)
				}
				if len(r.Next) == 0 {
					break
				}
				msg = r.Next[0]
			}
			if failure != "" || st.node.Status != model.StatusActive || disconnected != 1 {
				t.Fatal(failure, st, disconnected)
			}
		})
	}
}

func TestReinstallationGuardBeforeRegistrationAndDuringMaintenance(t *testing.T) {
	p := Reinstallation{NodeID: util.New()}
	for _, step := range []string{ReinstallAccess, ReinstallCleanup, ReinstallPrefix + "hysteria.install.certificate"} {
		l := Lifecycle{Store: &missingLifecycleNode{}}
		if result, err := l.Guard(context.Background(), p.Message(step)); err != nil || result != nil {
			t.Fatal(result, err)
		}
		l.Store = &lifecycleMemory{node: model.Node{ID: p.NodeID, Status: model.StatusMaintenance}}
		result, err := l.Guard(context.Background(), p.Message(step))
		if err != nil || result == nil || result.Status != queue.StatusFailed || !result.KeepOperationLock {
			t.Fatal(result, err)
		}
	}
}
