package operations

import (
	"context"
	"errors"
	"fmt"
	"laz/internal/common/digest"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
	"path/filepath"
	"testing"
	"time"
)

type failSettingsQueue struct{ queue.Store }

func (failSettingsQueue) EnqueueIfAbsent(context.Context, queue.Message) error {
	return errors.New("disk unavailable")
}

type failSettingsMarker struct{ AgentSettingsDeliveryStore }

func (failSettingsMarker) MarkAgentSettingsScheduled(util.UUID, uint64) error {
	return errors.New("main database unavailable")
}
func TestAgentSettingsDurableScheduling(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "main.db")
	st, err := store.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { st.Close() }()
	tr, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	h := AgentSettingsHandler{Store: st, Queue: tr}
	var ids []util.UUID
	for _, typ := range []model.NodeType{model.NodeTypeNativeHy2, model.NodeTypeNativeAmneziaWG} {
		_, _, a, err := st.CreateNodeWithInstanceAndAgentInstallation(model.Node{Name: fmt.Sprint(typ), Type: typ}, model.NodeInstance{Host: "192.0.2.10"}, model.AgentInstallation{AgentType: fmt.Sprint(typ), CertificateFingerprintSHA256: digest.Sum256([]byte(typ))})
		if err != nil {
			t.Fatal(err)
		}
		initial, err := st.PrepareAgentSettings(a.ID)
		if err != nil || initial.Revision != 1 {
			t.Fatal(initial, err)
		}
		ids = append(ids, a.ID)
	}
	if err = h.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	pending, err := tr.LeasePending(ctx, queue.ServerActorID, 10, time.Minute, ExpirationPolicy())
	if err != nil || len(pending) != 0 {
		t.Fatal("bootstrap created command", pending, err)
	}
	value := (model.ApplicationSettings{}).WithTelemetryDefaults()
	value.Name = "Rename"
	value.AvailabilityRetentionDays = 80
	value.TrafficRetentionDays = 45
	if err = st.SaveApplicationSettings(value); err != nil {
		t.Fatal(err)
	}
	if err = h.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	pending, err = tr.LeasePending(ctx, queue.ServerActorID, 10, time.Minute, ExpirationPolicy())
	if err != nil || len(pending) != 0 {
		t.Fatal("unrelated change created command", pending, err)
	}
	value.TelemetryIntervalSeconds = 300
	if err = st.SaveApplicationSettings(value); err != nil {
		t.Fatal(err)
	}
	// Repeated install step must not hide an update made after the bootstrap snapshot.
	initial, err := st.PrepareAgentSettings(ids[0])
	if err != nil || initial.Revision != 1 {
		t.Fatal("bootstrap snapshot changed", initial, err)
	}
	h.Queue = failSettingsQueue{tr}
	if h.Reconcile(ctx) == nil {
		t.Fatal("missing enqueue error")
	}
	h.Queue = tr
	h.Store = failSettingsMarker{st}
	if h.Reconcile(ctx) == nil {
		t.Fatal("missing marker error")
	}
	st.Close()
	st, err = store.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	h.Store = st
	h.Queue = tr
	if err = h.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if err = h.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	pending, err = tr.LeasePending(ctx, queue.ServerActorID, 10, time.Minute, ExpirationPolicy())
	if err != nil || len(pending) != 2 {
		t.Fatal("lost/duplicated update", pending, err)
	}
	for _, m := range pending {
		if d := time.Until(m.Deadline); d > 48*time.Hour || d < 47*time.Hour {
			t.Fatal("invalid expiry", d)
		}
		// Expiry is terminal, and reconciling the same desired revision cannot silently create a new command.
		if _, err = tr.DB().Exec(`update transport_outbox_messages set expiration_base_ms=?,available_at_ms=0 where id=?`, time.Now().Add(-AgentSettingsCommandLifetime-time.Second).UnixMilli(), m.ID.Bytes()); err != nil {
			t.Fatal(err)
		}
		if err = tr.RequeueExpiredLeases(ctx, queue.ServerActorID, ExpirationPolicy()); err != nil {
			t.Fatal(err)
		}
	}
	if err = h.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	pending, err = tr.LeasePending(ctx, queue.ServerActorID, 10, time.Minute, ExpirationPolicy())
	if err != nil || len(pending) != 0 {
		t.Fatal("terminal revision was recreated", pending, err)
	}
}
