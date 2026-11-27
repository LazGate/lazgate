package store

import (
	"testing"

	"laz/internal/server/common/model"
)

func TestUsageAggregation(t *testing.T) { testUsageAggregation(t, openTargetSQLite(t)) }

func testUsageAggregation(t *testing.T, st *SQLStore) {
	t.Helper()
	u := mustCreateUser(t, st, "aggregate-user")
	n := mustCreateNode(t, st, model.NodeTypeNativeHy2, "aggregate-node")
	instance, err := st.CreateNodeInstance(model.NodeInstance{NodeID: n.ID, Host: "192.0.2.2"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.CreateConnectionBundle(testHysteriaBundle(u.ID, n.ID, "Aggregate"))
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range []model.UsageRecord{
		{FromMS: 50, ToMS: 101, TXBytes: 2, RXBytes: 3},
		{FromMS: 110, ToMS: 120, TXBytes: 5, RXBytes: 7},
		{FromMS: 200, ToMS: 210, TXBytes: 11, RXBytes: 13},
		{FromMS: 10, ToMS: 100, TXBytes: 1000},
		{FromMS: 300, ToMS: 310, TXBytes: 1000},
	} {
		r.ConnectionID = b.Connection.ID
		if _, _, err := st.ApplyUsageRecords(testUUID(b.Connection.ID.String()+string(rune('a'+i))), instance.ID, []model.UsageRecord{r}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.UpdateConnectionDesiredStatus(b.Connection.ID, model.ConnectionStatusDeleted); err != nil {
		t.Fatal(err)
	}
	rows, err := st.AggregateUsage(100, 300, "hour")
	if err != nil || len(rows) != 1 {
		t.Fatalf("%+v %v", rows, err)
	}
	if rows[0].FromMS != 0 || rows[0].TXBytes != 16 || rows[0].RXBytes != 20 || len(rows[0].ActiveConnections) != 1 || rows[0].UserID != u.ID || rows[0].NodeInstanceID != instance.ID {
		t.Fatal(rows)
	}
	rows, err = st.AggregateUsage(100, 300, "hour")
	if err != nil || len(rows) != 1 || rows[0].TXBytes != 16 || rows[0].RXBytes != 20 {
		t.Fatalf("%+v %v", rows, err)
	}
	rows, err = st.AggregateUsage(1000, 2000, "hour")
	if err != nil || len(rows) != 0 {
		t.Fatalf("empty range: %+v %v", rows, err)
	}
}

func TestUsageAggregationDoesNotTruncateAtOldDashboardLimit(t *testing.T) {
	st := openTargetSQLite(t)
	u := mustCreateUser(t, st, "many-user")
	n := mustCreateNode(t, st, model.NodeTypeNativeHy2, "many-node")
	instance, err := st.CreateNodeInstance(model.NodeInstance{NodeID: n.ID, Host: "192.0.2.3"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.CreateConnectionBundle(testHysteriaBundle(u.ID, n.ID, "Many"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.exec(`with recursive seq(n) as (select 1 union all select n+1 from seq where n<200001)
 insert into usage_records(request_id,connection_id,node_instance_id,from_ms,to_ms,received_at_ms,tx_bytes,rx_bytes)
 select randomblob(16),?,?,100,101,102,1,2 from seq`, b.Connection.ID, instance.ID)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := st.AggregateUsage(99, 110, "hour")
	if err != nil || len(rows) != 1 || rows[0].TXBytes != 200001 || rows[0].RXBytes != 400002 {
		t.Fatalf("truncated: %+v %v", rows, err)
	}
}
