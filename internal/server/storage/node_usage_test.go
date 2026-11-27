package store

import (
	"fmt"
	"testing"

	"laz/internal/server/common/model"
)

func TestNodeUsageSummaryGroupsAllUserConnections(t *testing.T) {
	st := openTargetSQLite(t)
	user := mustCreateUser(t, st, "usage-user")
	node := mustCreateNode(t, st, model.NodeTypeNativeHy2, "usage-node")
	instance, err := st.CreateNodeInstance(model.NodeInstance{NodeID: node.ID, Host: "192.0.2.10"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 12; i++ {
		bundle, err := st.CreateConnectionBundle(testHysteriaBundle(user.ID, node.ID, fmt.Sprintf("Phone %d", i)))
		if err != nil {
			t.Fatal(err)
		}
		id := bundle.Connection.ID
		for j, rec := range []model.UsageRecord{
			{ConnectionID: id, FromMS: 10, ToMS: 20, TXBytes: 100, RXBytes: 200},
			{ConnectionID: id, FromMS: 110, ToMS: int64(120 + i), TXBytes: 3, RXBytes: 4},
		} {
			if _, _, err := st.ApplyUsageRecords(testUUID(fmt.Sprintf("report-%d-%d", i, j)), instance.ID, []model.UsageRecord{rec}); err != nil {
				t.Fatal(err)
			}
		}
	}
	summary, err := st.NodeUsageSummary(instance.ID, 100, 200, "usage")
	if err != nil {
		t.Fatal(err)
	}
	if summary.TXBytes != 36 || summary.RXBytes != 48 {
		t.Fatalf("daily totals must include connections beyond the ten rows: %+v", summary)
	}
	if len(summary.Hourly) != 0 {
		t.Fatal("users section must not load the chart")
	}
	if len(summary.Users) != 1 {
		t.Fatalf("expected one grouped user: %+v", summary.Users)
	}
	group := summary.Users[0]
	if group.UserID != user.ID || len(group.Connections) != 12 || group.TXBytes != 36 || group.RXBytes != 48 {
		t.Fatalf("user totals must include every connection in the period: %+v", group)
	}
	empty, err := st.NodeUsageSummary(testUUID("missing"), 100, 200, "usage")
	if err != nil || len(empty.Users) != 0 || empty.TXBytes != 0 || empty.RXBytes != 0 {
		t.Fatalf("empty summary: %+v %v", empty, err)
	}
}

func TestNodeUsageSummaryPeriodBoundaries(t *testing.T) {
	st := openTargetSQLite(t)
	user := mustCreateUser(t, st, "period-user")
	node := mustCreateNode(t, st, model.NodeTypeNativeHy2, "period-node")
	instance, err := st.CreateNodeInstance(model.NodeInstance{NodeID: node.ID, Host: "192.0.2.11"})
	if err != nil {
		t.Fatal(err)
	}
	for i, records := range [][]model.UsageRecord{
		{{FromMS: 0, ToMS: 100, TXBytes: 900}},   // Ends exactly at midnight.
		{{FromMS: 200, ToMS: 210, TXBytes: 900}}, // Starts at the period end.
		{{FromMS: 90, ToMS: 110, TXBytes: 3, RXBytes: 4}, {FromMS: 190, ToMS: 210, TXBytes: 5, RXBytes: 6}},
	} {
		bundle, err := st.CreateConnectionBundle(testHysteriaBundle(user.ID, node.ID, fmt.Sprintf("Period-%d", i)))
		if err != nil {
			t.Fatal(err)
		}
		for j, record := range records {
			record.ConnectionID = bundle.Connection.ID
			if _, _, err = st.ApplyUsageRecords(testUUID(fmt.Sprintf("period-%d-%d", i, j)), instance.ID, []model.UsageRecord{record}); err != nil {
				t.Fatal(err)
			}
		}
	}
	summary, err := st.NodeUsageSummary(instance.ID, 100, 200, "traffic")
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.Users) != 0 || summary.TXBytes != 5 || summary.RXBytes != 6 {
		t.Fatalf("unexpected period: %+v", summary)
	}
	if len(summary.Hourly) != 1 || summary.Hourly[0].TXBytes != summary.TXBytes || summary.Hourly[0].RXBytes != summary.RXBytes {
		t.Fatalf("graph differs from totals: %+v", summary.Hourly)
	}
}
