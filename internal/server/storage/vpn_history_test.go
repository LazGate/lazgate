package store

import (
	"fmt"
	"testing"
	"time"

	"laz/internal/server/common/model"
)

func TestVPNHistoryReplayAndLateRecovery(t *testing.T) {
	st := openTargetSQLite(t)
	at := time.Now().Add(-time.Hour).UnixMilli()
	base := []model.NodeStatusInterval{
		{NodeInstanceID: testUUID("n"), AgentInstallationID: testUUID("a"), Status: "offline", StartedAtMS: at, EndedAtMS: at + 300000},
	}
	for _, v := range []model.NodeStatusInterval{
		{ID: testUUID("1"), NodeInstanceID: testUUID("n"), AgentInstallationID: testUUID("a"), Status: "active", StartedAtMS: at, EndedAtMS: at + 60000},
		{ID: testUUID("2"), NodeInstanceID: testUUID("n"), AgentInstallationID: testUUID("a"), Status: "failed", StartedAtMS: at + 60000, EndedAtMS: at + 120000},
		{ID: testUUID("3"), NodeInstanceID: testUUID("n"), AgentInstallationID: testUUID("a"), Status: "active", StartedAtMS: at + 120000, EndedAtMS: at + 180000},
	} {
		if err := st.ApplyVPNState(v); err != nil {
			t.Fatal(err)
		}
		if err := st.ApplyVPNState(v); err != nil {
			t.Fatal(err)
		}
		v.NodeInstanceID = testUUID("wrong")
		if err := st.ApplyVPNState(v); err != nil {
			t.Fatal("independent instance ID rejected", err)
		}
	}
	rows, err := st.vpnHistory("where node_instance_id=?", testUUID("n"))
	if err != nil || len(rows) != 3 {
		t.Fatalf("%v %v", rows, err)
	}
	got := overlayVPNHistory(base, rows)
	if len(got) != 4 {
		t.Fatalf("%+v", got)
	}
	for i, want := range []string{"online", "offline", "online", "unknown"} {
		if got[i].Status != want || !got[i].VPNObserved {
			t.Fatalf("%+v", got)
		}
	}
}

func BenchmarkOverlayVPNHistory14Days(b *testing.B) {
	at := time.Now().Add(-14 * 24 * time.Hour).UnixMilli()
	base := []model.NodeStatusInterval{{NodeInstanceID: testUUID("n"), Status: "offline", StartedAtMS: at, EndedAtMS: at + 14*24*3600000}}
	records := make([]model.NodeStatusInterval, 14*24*60)
	for i := range records {
		records[i] = model.NodeStatusInterval{ID: testUUID(fmt.Sprint(i)), NodeInstanceID: testUUID("n"), Status: "active", StartedAtMS: at + int64(i)*60000, EndedAtMS: at + int64(i+1)*60000}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := overlayVPNHistory(base, records)
		if len(out) != 1 {
			b.Fatal(len(out))
		}
	}
}
