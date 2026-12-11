package operations

import (
	"context"
	"errors"
	"testing"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
)

func TestSettingsCheckIsReadOnlyAndRequired(t *testing.T) {
	for _, network := range []bool{false, true} {
		p := SettingsUpdate{OperationID: testID("check"), NodeID: testID("node")}
		if network {
			p.Network = &provisioning.NetworkSettings{}
		}
		h := SettingsUpdateHandler{Check: func(context.Context, SettingsUpdate) (string, error) { return "", nil }}
		r, err := h.Handle(context.Background(), p.Message(SettingsCheck))
		next := SettingsApply
		if network {
			next = SettingsNetwork
		}
		if err != nil || len(r.Next) != 1 || r.Next[0].Type != next {
			t.Fatalf("%+v %v", r, err)
		}
		h.Check = func(context.Context, SettingsUpdate) (string, error) { return "subnet conflict", nil }
		r, err = h.Handle(context.Background(), p.Message(SettingsCheck))
		if err != nil || len(r.Next) != 0 || r.Status != queue.StatusFailed || r.PublicReason != "subnet conflict" {
			t.Fatalf("%+v %v", r, err)
		}
		h.Check = nil
		r, err = h.Handle(context.Background(), p.Message(SettingsCheck))
		if err != nil || len(r.Next) != 0 || r.Status != queue.StatusFailed {
			t.Fatalf("%+v %v", r, err)
		}
	}
}

func TestSettingsUpdateRequiresAcknowledgementBeforePublishing(t *testing.T) {
	ctx := context.Background()
	payload := SettingsUpdate{OperationID: testID("test"), NodeID: testID("node")}
	msg := payload.Message(SettingsApply)
	offline := errors.New("agent unavailable")
	attempts := 0
	handler := SettingsUpdateHandler{
		Apply: func(_ context.Context, id util.UUID, _ SettingsUpdate, rollback bool) (string, error) {
			if rollback || id != msg.ID {
				t.Fatalf("unexpected request %q, rollback=%v", id, rollback)
			}
			attempts++
			if attempts == 1 {
				return "", offline
			}
			return "", nil
		},
		Publish: func(SettingsUpdate) (string, error) { return "", nil },
	}
	if r, err := handler.Handle(ctx, msg); len(r.ConfigurationEvidence) > 0 || !errors.Is(err, offline) || r.RetryAt.IsZero() || len(r.Next) != 0 {
		t.Fatalf("offline: %+v, %v", r, err)
	}
	r, err := handler.Handle(ctx, msg)
	if err != nil || r.ConfigurationEvidence["applied"] == nil || len(r.Next) != 1 || r.Next[0].Type != SettingsPublish {
		t.Fatalf("confirmed: %+v, %v", r, err)
	}
	r, err = handler.Handle(ctx, r.Next[0])
	if err != nil || r.Status != queue.StatusApplied || len(r.Next) != 0 {
		t.Fatalf("published: %+v, %v", r, err)
	}
}

func TestSettingsUpdateRejectionSchedulesRollbackInsteadOfPublishing(t *testing.T) {
	ctx := context.Background()
	payload := SettingsUpdate{OperationID: testID("test"), NodeID: testID("node")}
	handler := SettingsUpdateHandler{
		Apply: func(_ context.Context, _ util.UUID, _ SettingsUpdate, rollback bool) (string, error) {
			if !rollback {
				return "port occupied", nil
			}
			return "", nil
		},
		Publish: func(SettingsUpdate) (string, error) { t.Fatal("failed configuration published"); return "", nil },
	}
	r, err := handler.Handle(ctx, payload.Message(SettingsApply))
	if err != nil || r.PublicReason != "port occupied" || len(r.Next) != 1 || r.Next[0].Type != SettingsRollback {
		t.Fatalf("rejected: %+v, %v", r, err)
	}
	r, err = handler.Handle(ctx, r.Next[0])
	if err != nil || r.ConfigurationEvidence["restored"] == nil || r.OperationState != "restored" || r.KeepOperationLock {
		t.Fatalf("restored: %+v, %v", r, err)
	}
}
