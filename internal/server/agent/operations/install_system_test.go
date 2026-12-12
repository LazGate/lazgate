package operations

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/firewall"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	"strings"
	"testing"
	"time"
)

func TestInstallSystemResumesAndHonorsChoice(t *testing.T) {
	for _, tc := range []struct {
		name, status       string
		allow, fail, retry bool
	}{
		{name: "declined"}, {name: "completed", status: "DONE\nupdated", allow: true},
		{name: "running", status: "RUNNING\n", allow: true, retry: true}, {name: "reboot", status: "REBOOT\n", allow: true, retry: true},
		{name: "failed", status: "FAILED\n100\nrepository failed", allow: true, fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := queue.Message{ID: util.New(), Type: "hysteria.install.install_or_detect", Payload: []byte(`{"preserved":"identity"}`)}
			id := util.New()
			m := PrepareInstallSystem(id, provisioning.SSHConfig{Host: "192.0.2.1", Port: 22, User: "manager", PrivateKey: "secret-key"}, tc.allow, nil, next)
			// Round trip the encrypted queue's plaintext payload across a worker restart.
			raw, _ := json.Marshal(m)
			m = queue.Message{}
			if e := json.Unmarshal(raw, &m); e != nil {
				t.Fatal(e)
			}
			upgrades, dependencies := 0, 0
			h := InstallSystemHandler{Run: func(_ context.Context, s InstallSystemState, cmd string) (string, error) {
				if s.OperationID != id || s.PrivateKey != "secret-key" {
					t.Fatal("identity lost")
				}
				if strings.Contains(cmd, "lazgate-upgrade-") {
					upgrades++
					return tc.status, nil
				}
				dependencies++
				if cmd == provisioning.InspectPlatform {
					return "ubuntu\n24.04\nx86_64\n6.8", nil
				}
				return "", nil
			}}
			r, e := h.Handle(context.Background(), m)
			if e != nil {
				t.Fatal(e)
			}
			if (r.Status == queue.StatusFailed) != tc.fail {
				t.Fatalf("unexpected result %+v", r)
			}
			if (upgrades == 1) != tc.allow {
				t.Fatal("upgrade consent ignored")
			}
			if tc.fail || tc.retry {
				if dependencies != 0 {
					t.Fatal("dependencies ran before upgrade completed")
				}
			} else if dependencies == 0 {
				t.Fatal("missing dependency verification")
			}
			if tc.retry {
				if len(r.Next) != 1 || r.Next[0].Type != InstallSystem || r.Next[0].ExpirationBase != m.ExpirationBase {
					t.Fatal("lost resumable state")
				}
			} else if !tc.fail {
				if r.Next[0].ID != next.ID || string(r.Next[0].Payload) != string(next.Payload) {
					t.Fatal("next operation changed")
				}
			}
		})
	}
}
func TestInstallSystemSSHDisruptionAndTrust(t *testing.T) {
	for _, err := range []error{errors.New("connection lost"), provisioning.ErrSSHTrust} {
		m := PrepareInstallSystem(util.New(), provisioning.SSHConfig{}, true, nil, queue.Message{ID: util.New()})
		h := InstallSystemHandler{Run: func(context.Context, InstallSystemState, string) (string, error) { return "", err }}
		r, e := h.Handle(context.Background(), m)
		if errors.Is(err, provisioning.ErrSSHTrust) {
			if r.Status != queue.StatusFailed || e != nil {
				t.Fatal(r, e)
			}
		} else if e == nil || !r.RetryAt.After(time.Now()) {
			t.Fatal("lost reconnect", r, e)
		}
	}
}

func TestSystemPreparationRenewsAWGDeadlineWithoutChangingIdentity(t *testing.T) {
	op, node := util.New(), util.New()
	payload, _ := json.Marshal(map[string]any{"operation_id": op, "state": map[string]any{"deadline": time.Now().Add(-time.Hour), "identity": map[string]any{"node_id": node, "private_key": "preserved-key"}}})
	next := queue.Message{ID: util.New(), Type: "awg.install.prepare", Payload: payload}
	m := PrepareInstallSystem(op, provisioning.SSHConfig{}, false, nil, next)
	h := InstallSystemHandler{Run: func(_ context.Context, _ InstallSystemState, cmd string) (string, error) {
		if cmd == provisioning.InspectPlatform {
			return "ubuntu\n24.04\nx86_64\n6.8", nil
		}
		return "", nil
	}}
	r, err := h.Handle(context.Background(), m)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		OperationID util.UUID `json:"operation_id"`
		State       struct {
			Deadline time.Time `json:"deadline"`
			Identity struct {
				NodeID     util.UUID `json:"node_id"`
				PrivateKey string    `json:"private_key"`
			} `json:"identity"`
		} `json:"state"`
	}
	if err = json.Unmarshal(r.Next[0].Payload, &got); err != nil {
		t.Fatal(err)
	}
	if got.OperationID != op || got.State.Identity.NodeID != node || got.State.Identity.PrivateKey != "preserved-key" || !got.State.Deadline.After(time.Now()) {
		t.Fatal("identity/deadline damaged")
	}
}

func TestSystemContinuationAndCancellationRefreshAccess(t *testing.T) {
	key, _, err := provisioning.GenerateSSHKey()
	if err != nil {
		t.Fatal(err)
	}
	node, instance, installation := util.New(), util.New(), util.New()
	st := refreshedReinstallStore{instance: model.NodeInstance{ID: instance, NodeID: node, Host: "192.0.2.2", SSHPort: 2222, SSHUser: "management", SSHKey: key}, agent: model.AgentInstallation{ID: installation, NodeInstanceID: instance}}
	seed, _ := json.Marshal(map[string]any{"state": map[string]any{"node_id": node, "node_instance_id": instance, "installation_id": installation, "input": map[string]any{}, "private_key": "stale"}})
	m := PrepareInstallSystem(util.New(), provisioning.SSHConfig{Host: "192.0.2.1", Port: 22, User: "old", PrivateKey: "stale"}, true, nil, queue.Message{ID: util.New(), Type: "hysteria.install.write_config", Payload: seed})
	for _, cancel := range []bool{false, true} {
		calls := 0
		h := InstallSystemHandler{Trust: st, Run: func(_ context.Context, s InstallSystemState, _ string) (string, error) {
			calls++
			if s.Port != 2222 || s.PrivateKey != key || s.User != "management" {
				t.Fatal("stale SSH access")
			}
			if cancel {
				return "STOPPED", nil
			}
			return "RUNNING", nil
		}}
		if cancel {
			_, err = h.HandleCancellation(context.Background(), m)
		} else {
			_, err = h.Handle(context.Background(), m)
		}
		if err != nil || calls == 0 {
			t.Fatal(calls, err)
		}
		changed := st
		changed.agent.ID = util.New()
		h.Trust = changed
		calls = 0
		if cancel {
			_, _ = h.HandleCancellation(context.Background(), m)
		} else {
			_, _ = h.Handle(context.Background(), m)
		}
		if calls != 0 {
			t.Fatal("replaced installation executed")
		}
	}
}

func TestSystemCancellationUsesCurrentStageAttempt(t *testing.T) {
	for _, status := range []string{"STOPPED", "RUNNING"} {
		operation, attempt := util.New(), util.New()
		ctx := provisioning.WithStages(context.Background(), operation, attempt)
		m := PrepareInstallSystem(operation, provisioning.SSHConfig{}, true, nil, queue.Message{ID: util.New()})
		var actual string
		h := InstallSystemHandler{Run: func(_ context.Context, _ InstallSystemState, script string) (string, error) {
			actual = script
			return status, nil
		}}
		result, err := h.HandleCancellation(ctx, m)
		if err != nil {
			t.Fatal(err)
		}
		var expected string
		_, err = provisioning.CancelStages(ctx, func(_ context.Context, script string) (string, error) { expected = script; return status, nil })
		if err != nil || actual != expected || !strings.Contains(actual, attempt.String()) {
			t.Fatal("cancellation did not fence the current attempt")
		}
		if status == "STOPPED" && result.OperationState != "cancelled" {
			t.Fatal(result)
		}
		if status == "RUNNING" && (result.OperationState == "cancelled" || !result.KeepOperationLock) {
			t.Fatal("unconfirmed cancellation released operation")
		}
	}
}

func TestInstallLogsFirewallRollbackBeforePackageOutcome(t *testing.T) {
	for _, status := range []string{"FAILED\n100\nrepository failed", "REBOOT\n"} {
		op := util.New()
		msg := PrepareInstallSystem(op, provisioning.SSHConfig{}, true, nil, queue.Message{ID: util.New()})
		msg.Type = InstallFirewall
		var snapshot provisioning.ServerSnapshot
		for key, value := range map[string]any{
			provisioning.UFWPolicyFactID:   provisioning.UFWPolicyFact{EnableUFW: true, Mode: firewall.UFWInactive},
			provisioning.UFWHostPlanFactID: []firewall.PlanEntry{{Requirement: firewall.Requirement{Flow: firewall.Flow{Family: firewall.IPv4, Direction: firewall.Incoming, Transport: firewall.TCP, Port: 22}, Reason: "Management SSH"}}},
			provisioning.UFWRecoveryFactID: "baseline",
		} {
			raw, _ := json.Marshal(value)
			snapshot.Facts = append(snapshot.Facts, provisioning.ServerFact{ID: key, Status: provisioning.FactConfirmed, Value: raw})
		}
		journal := new(updateRecorder)
		ctx := provisioning.WithActionRecorder(provisioning.WithServerSnapshot(t.Context(), snapshot), journal, msg.ID, msg.Type)
		handler := InstallSystemHandler{Run: func(_ context.Context, _ InstallSystemState, cmd string) (string, error) {
			if strings.HasSuffix(cmd, " ufw-stage") {
				return "staging_failed:vpn_boot::vpn_marker", nil
			}
			if cmd == provisioning.UpgradeScript(op) {
				if len(journal.actions) != 1 || !strings.Contains(journal.actions[0].Output, "invalid installed VPN firewall marker") {
					t.Fatal("missing UFW cause before package work", journal.actions)
				}
				return status, nil
			}
			return "", nil
		}}
		result, err := handler.Handle(ctx, msg)
		if err != nil || len(result.Next) != 1 || result.Next[0].Type != InstallSystem {
			t.Fatal(result, err)
		}
		result, err = handler.Handle(ctx, result.Next[0])
		if err != nil || len(journal.actions) != 1 || (status == "REBOOT\n") != (len(result.Next) == 1) {
			t.Fatal(result, err, journal.actions)
		}
	}
}
