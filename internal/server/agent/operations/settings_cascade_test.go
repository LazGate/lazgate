package operations

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"laz/internal/common/util"
)

func TestSettingsCascadeConfirmationAndCoordinatedRollback(t *testing.T) {
	for _, failure := range []string{"", SettingsApply, SettingsTunnelApply, SettingsTunnelVerify, SettingsRoutingApply, SettingsRoutingVerify} {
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
				want := []string{SettingsApply, SettingsTunnelApply, SettingsTunnelVerify, SettingsRoutingApply, SettingsRoutingVerify, SettingsPublish, SettingsCascadeCleanup}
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
