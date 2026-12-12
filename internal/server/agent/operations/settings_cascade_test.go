package operations

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"laz/internal/common/util"
)

func TestSettingsCascadeConfirmationAndCoordinatedRollback(t *testing.T) {
	for _, failure := range []string{"", SettingsApply, SettingsTunnelApply, SettingsTunnelVerify, SettingsRoutingFirewall, SettingsRoutingApply, SettingsRoutingVerify} {
		t.Run(failure, func(t *testing.T) {
			var calls []string
			h := SettingsUpdateHandler{
				Check: func(context.Context, SettingsUpdate) (string, error) { return "", nil },
				PrepareRelated: func(_ context.Context, p *SettingsUpdate) error {
					p.Related = []CascadeUpdate{{NodeID: util.New(), UpdateTunnel: true, UpdateRouting: true, Snapshot: []byte(`{"saved":true}`)}}
					return nil
				},
				Apply: func(_ context.Context, _ util.UUID, p SettingsUpdate, rollback bool) (string, error) {
					if len(p.Related) != 1 || len(p.Related[0].Snapshot) == 0 {
						t.Fatal("lost durable snapshots")
					}
					if rollback {
						calls = append(calls, "vpn.rollback")
						return "", nil
					}
					calls = append(calls, SettingsApply)
					if failure == SettingsApply {
						return "VPN rejected settings", nil
					}
					return "", nil
				},
				RelatedStep: func(_ context.Context, p SettingsUpdate, step string) error {
					calls = append(calls, step)
					if step == failure {
						return errors.New("entry-a: connection refused")
					}
					return nil
				},
				Publish: func(SettingsUpdate) (string, error) { calls = append(calls, SettingsPublish); return "", nil },
			}
			p := SettingsUpdate{OperationID: util.New(), NodeID: util.New()}
			msg := p.Message(SettingsCheck)
			var result Result
			for i := 0; i < 20; i++ {
				var err error
				result, err = h.Handle(context.Background(), msg)
				if err != nil {
					t.Fatal(err)
				}
				if len(result.Next) == 0 {
					break
				}
				msg = result.Next[0]
				if err = json.Unmarshal(msg.Payload, &p); err != nil {
					t.Fatal(err)
				}
			}
			if failure == "" {
				want := []string{SettingsApply, SettingsTunnelApply, SettingsTunnelVerify, SettingsRoutingFirewall, SettingsRoutingApply, SettingsRoutingVerify, SettingsPublish, SettingsCascadeCleanup}
				if !reflect.DeepEqual(calls, want) {
					t.Fatal(calls)
				}
			} else {
				if result.OperationState != "restored" {
					t.Fatal(result)
				}
				if !reflect.DeepEqual(calls[len(calls)-2:], []string{"vpn.rollback", SettingsRollback}) {
					t.Fatal(calls)
				}
				for _, step := range calls {
					if step == SettingsPublish {
						t.Fatal("published before all confirmations")
					}
				}
			}
		})
	}
}

func TestSettingsRecoveryCommitsOnlyAfterCascadeVerification(t *testing.T) {
	for _, expired := range []bool{false, true} {
		var calls []string
		p := SettingsUpdate{OperationID: util.New(), NodeID: util.New(), Related: []CascadeUpdate{{UpdateTunnel: true, UpdateRouting: true}}}
		handler := SettingsUpdateHandler{
			Apply: func(_ context.Context, _ util.UUID, p SettingsUpdate, _ bool) (string, error) {
				if !p.DeferRecoveryCommit {
					t.Fatal("VPN apply could disarm recovery")
				}
				calls = append(calls, SettingsApply)
				return "", nil
			},
			RelatedStep: func(_ context.Context, _ SettingsUpdate, step string) error {
				calls = append(calls, step)
				return nil
			},
			RelatedRecovery: func(_ context.Context, _ SettingsUpdate, action string) error {
				calls = append(calls, "cascade."+action)
				if action == "check" && expired && slices.Contains(calls, SettingsRoutingVerify) {
					return ErrSettingsRecoveryExpired
				}
				return nil
			},
			VPNRecovery: func(_ context.Context, _ SettingsUpdate, action string) (string, error) {
				calls = append(calls, "vpn."+action)
				if action == "check" {
					return "pending", nil
				}
				return "committed", nil
			},
			Publish: func(SettingsUpdate) (string, error) { calls = append(calls, SettingsPublish); return "", nil },
		}
		message := p.Message(SettingsApply)
		for i := 0; i < 10; i++ {
			result, err := handler.Handle(t.Context(), message)
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Next) == 0 {
				break
			}
			message = result.Next[0]
			if message.Type == SettingsRollback {
				break
			}
		}
		if expired {
			if message.Type != SettingsRollback || slices.Contains(calls, "vpn.commit") || slices.Contains(calls, "cascade.commit") {
				t.Fatal(calls)
			}
		} else if !reflect.DeepEqual(calls, []string{
			"cascade.arm", SettingsApply, "cascade.check", "vpn.check", SettingsTunnelApply,
			"cascade.check", "vpn.check", SettingsTunnelVerify, "cascade.check", "vpn.check", SettingsRoutingFirewall, "cascade.check", "vpn.check", SettingsRoutingApply,
			"cascade.check", "vpn.check", SettingsRoutingVerify, "cascade.check", "vpn.check", "cascade.commit",
			"vpn.commit", SettingsPublish, "cascade.forget", SettingsCascadeCleanup, "vpn.forget",
		}) {
			t.Fatal(calls)
		}
	}
}

func TestSettingsContinuationAfterWatchdogUsesFreshRecovery(t *testing.T) {
	p := SettingsUpdate{OperationID: util.New(), NodeID: util.New()}
	attempt := util.New()
	replay, err := PrepareContinuation("masque.update", p.Message(SettingsApply), attempt, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	runs := 0
	h := SettingsUpdateHandler{
		VPNRecovery: func(_ context.Context, previous SettingsUpdate, action string) (string, error) {
			if previous.RecoveryID() != p.OperationID || action != "abort" {
				t.Fatalf("unexpected previous recovery %v %s", previous.RecoveryID(), action)
			}
			return "rolled-back", nil
		},
		Apply: func(_ context.Context, _ util.UUID, fresh SettingsUpdate, _ bool) (string, error) {
			if fresh.RecoveryID() != attempt || fresh.OperationID != p.OperationID || !fresh.PreviousRecovery.IsZero() {
				t.Fatal(fresh)
			}
			runs++
			return "", nil
		},
	}
	result, err := h.Handle(t.Context(), replay)
	if err != nil || len(result.Next) != 1 || result.Next[0].Type != SettingsApply ||
		result.Next[0].ID == p.Message(SettingsApply).ID || runs != 0 {
		t.Fatal(result, err, runs)
	}
	if result, err := h.Handle(t.Context(), result.Next[0]); err != nil || len(result.Next) != 1 || runs != 1 {
		t.Fatal(result, err, runs)
	}
}

func TestSettingsGroupCommitSurvivesPartialDelivery(t *testing.T) {
	p := SettingsUpdate{OperationID: util.New(), NodeID: util.New(), DeferRecoveryCommit: true, GroupDecision: true,
		Related: []CascadeUpdate{{UpdateTunnel: true}}}
	decision, vpn, cascade := "pending", "pending", "pending"
	disconnected := true
	published := false
	h := SettingsUpdateHandler{
		GroupRecovery: func(_ context.Context, _ SettingsUpdate, action string) (string, error) {
			if action == "commit" {
				if vpn != "prepared" || cascade != "prepared" || decision != "pending" {
					t.Fatal("group was decided before all votes or more than once")
				}
				decision = "commit"
			}
			return decision, nil
		},
		RelatedRecovery: func(_ context.Context, _ SettingsUpdate, action string) error {
			if action == "vote" {
				cascade = "prepared"
			} else if action == "commit" {
				cascade = "committed"
			}
			return nil
		},
		VPNRecovery: func(_ context.Context, _ SettingsUpdate, action string) (string, error) {
			if action == "vote" {
				vpn = "prepared"
			} else if action == "commit" {
				if disconnected {
					return "", errors.New("injected SSH disconnect")
				}
				vpn = "committed"
			}
			return vpn, nil
		},
		Publish: func(SettingsUpdate) (string, error) { published = true; return "", nil },
	}
	message := p.Message(SettingsPublish)
	result, err := h.Handle(t.Context(), message)
	if err == nil || result.RetryAt.IsZero() || len(result.Next) != 0 || decision != "commit" ||
		vpn != "prepared" || cascade != "committed" || published {
		t.Fatal(result, err, decision, vpn, cascade, published)
	}
	disconnected = false
	result, err = h.Handle(t.Context(), message)
	if err != nil || len(result.Next) != 1 || result.Next[0].Type != SettingsCascadeCleanup ||
		vpn != "committed" || cascade != "committed" || !published {
		t.Fatal(result, err, vpn, cascade, published)
	}
}

func TestSettingsPlanSkipsUnaffectedComponents(t *testing.T) {
	for _, tc := range []struct{ tunnel, routing bool }{{true, false}, {false, true}, {true, true}, {false, false}} {
		p := SettingsUpdate{Related: []CascadeUpdate{{UpdateTunnel: tc.tunnel, UpdateRouting: tc.routing}}}
		steps := p.PlannedSteps()
		contains := func(v string) bool {
			for _, s := range steps {
				if s == v {
					return true
				}
			}
			return false
		}
		if contains(SettingsTunnelApply) != tc.tunnel || contains(SettingsTunnelVerify) != tc.tunnel || contains(SettingsRoutingApply) != tc.routing || contains(SettingsRoutingVerify) != tc.routing {
			t.Fatal(steps)
		}
	}
}
