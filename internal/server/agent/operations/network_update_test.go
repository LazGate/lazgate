package operations

import (
	"context"
	"errors"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
	"reflect"
	"testing"
	"time"
)

func TestNetworkUpdateOrderAndRollback(t *testing.T) {
	for _, fail := range []string{"", SettingsApply, SettingsDNS, SettingsCleanup} {
		t.Run(fail, func(t *testing.T) {
			var calls []string
			old := &ddns.Installation{EntryID: util.New(), Subdomain: "old", IPMode: "v4", IPv4: "8.8.8.8"}
			next := *old
			next.Subdomain = "new"
			next.IPv4 = "1.1.1.1"
			p := SettingsUpdate{OperationID: util.New(), NodeID: util.New(), Network: &provisioning.NetworkSettings{OutgoingIPv6: provisioning.IPv6Auto, DDNS: &next}, PreviousDDNS: old}
			h := SettingsUpdateHandler{
				Prepare: func(_ context.Context, p *SettingsUpdate) (string, error) {
					calls = append(calls, "network")
					p.ResolvedDDNS = &next
					p.DNSDeadlineMS = time.Now().Add(time.Minute).UnixMilli()
					return "", nil
				},
				DNS: func(_ context.Context, p SettingsUpdate, rollback bool) error {
					if p.ResolvedDDNS == nil || p.ResolvedDDNS.IPv4 != next.IPv4 {
						t.Fatal("lost resolved addresses")
					}
					if rollback {
						calls = append(calls, "restoreDNS")
						return nil
					}
					calls = append(calls, "dns")
					if fail == SettingsDNS {
						return errors.New("DNS write failed")
					}
					return nil
				},
				WaitDNS: func(context.Context, SettingsUpdate) error { calls = append(calls, "waitDNS"); return nil },
				Apply: func(_ context.Context, _ util.UUID, _ SettingsUpdate, rollback bool) (string, error) {
					if rollback {
						calls = append(calls, "restoreVPN")
						return "", nil
					}
					calls = append(calls, "apply")
					if fail == SettingsApply {
						return "port in use", nil
					}
					return "", nil
				},
				Cleanup: func(context.Context, SettingsUpdate) error {
					calls = append(calls, "cleanup")
					if fail == SettingsCleanup {
						return errors.New("DNS cleanup failed")
					}
					return nil
				},
				Publish: func(SettingsUpdate) (string, error) { calls = append(calls, "publish"); return "", nil },
			}
			msg := p.Message(SettingsNetwork)
			for i := 0; i < 10; i++ {
				r, err := h.Handle(context.Background(), msg)
				if err != nil {
					if (fail == SettingsDNS || fail == SettingsCleanup) && !r.RetryAt.IsZero() && len(r.Next) == 0 {
						break
					}
					t.Fatal(err)
				}
				if len(r.Next) == 0 {
					if fail != "" && r.OperationState != "restored" {
						t.Fatal(r)
					}
					break
				}
				msg = r.Next[0]
			}
			if fail == "" {
				if !reflect.DeepEqual(calls, []string{"network", "dns", "waitDNS", "apply", "cleanup", "publish"}) {
					t.Fatal(calls)
				}
			} else if fail == SettingsDNS || fail == SettingsCleanup {
				for _, call := range calls {
					if call == "restoreDNS" || call == "restoreVPN" {
						t.Fatal("rolled back unknown DNS result")
					}
				}
			} else {
				if calls[len(calls)-2] != "restoreDNS" || calls[len(calls)-1] != "restoreVPN" {
					t.Fatal(calls)
				}
				for _, c := range calls {
					if c == "publish" || c == "save" {
						t.Fatal("failed operation published")
					}
				}
			}
		})
	}
}
func TestDNSWaitDoesNotApplyBeforePropagation(t *testing.T) {
	p := SettingsUpdate{OperationID: util.New(), Network: &provisioning.NetworkSettings{}, DNSDeadlineMS: time.Now().Add(time.Minute).UnixMilli()}
	h := SettingsUpdateHandler{WaitDNS: func(context.Context, SettingsUpdate) error { return ddns.ErrDNSPending }}
	r, err := h.Handle(context.Background(), p.Message(SettingsDNSWait))
	if err != nil || r.RetryAt.IsZero() || len(r.Next) != 0 {
		t.Fatal(r, err)
	}
	p.DNSDeadlineMS = 1
	r, err = h.Handle(context.Background(), p.Message(SettingsDNSWait))
	if err != nil || r.Status != queue.StatusFailed || len(r.Next) != 0 || !r.KeepOperationLock || r.PublicReason == "" {
		t.Fatal(r, err)
	}
}
