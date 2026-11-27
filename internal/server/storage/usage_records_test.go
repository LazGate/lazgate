package store

import (
	"bytes"
	"fmt"
	"math"
	"testing"

	"laz/internal/server/common/model"
)

func TestUsageReturningTotals(t *testing.T) {
	testUsageReturningTotals(t, openTargetSQLite(t))
}

func testUsageReturningTotals(t *testing.T, st *SQLStore) {
	t.Helper()
	user := mustCreateUser(t, st, "returning-totals")
	node := mustCreateNode(t, st, model.NodeTypeNativeHy2, "returning-totals")
	instance, err := st.CreateNodeInstance(model.NodeInstance{NodeID: node.ID, Host: "192.0.2.93"})
	if err != nil {
		t.Fatal(err)
	}
	var records []model.UsageRecord
	for i := 0; i < 3; i++ {
		bundle, err := st.CreateConnectionBundle(testHysteriaBundle(user.ID, node.ID, fmt.Sprintf("returning-%d", i)))
		if err != nil {
			t.Fatal(err)
		}
		records = append(records, model.UsageRecord{ConnectionID: bundle.Connection.ID, FromMS: 1, ToMS: 2, TXBytes: int64(i), RXBytes: int64(2 * i)})
	}
	for attempt, request := range []string{"returning-first", "returning-next", "returning-first"} {
		totals, duplicate, err := st.ApplyUsageRecords(testUUID(request), instance.ID, records)
		if err != nil || duplicate != (attempt == 2) || len(totals) != len(records) {
			t.Fatalf("attempt %d: totals=%v duplicate=%v error=%v", attempt, totals, duplicate, err)
		}
		for i, total := range totals {
			if i > 0 && bytes.Compare(totals[i-1].ConnectionID[:], total.ConnectionID[:]) >= 0 {
				t.Fatal("ACK totals are not sorted by connection ID")
			}
			for _, record := range records {
				if record.ConnectionID == total.ConnectionID {
					factor := int64(min(attempt+1, 2))
					if total.TXBytes != factor*record.TXBytes || total.RXBytes != factor*record.RXBytes || total.UpdatedAtMS == 0 {
						t.Fatalf("unexpected current total: %+v", total)
					}
				}
			}
		}
	}
	for _, request := range []string{"returning-first", "returning-invalid"} {
		if _, _, err := st.ApplyUsageRecords(testUUID(request), instance.ID, append(records, records[0])); err == nil {
			t.Fatal("duplicate connection accepted")
		}
	}
}

func TestSQLiteUsageRecordsAtomicity(t *testing.T) {
	testUsageRecordsAtomicity(t, openTargetSQLite(t))
}

func TestUsageBatchRollbackAcrossChunks(t *testing.T) {
	testUsageBatchRollbackAcrossChunks(t, openTargetSQLite(t))
}

func testUsageBatchRollbackAcrossChunks(t *testing.T, st *SQLStore) {
	t.Helper()
	user := mustCreateUser(t, st, "batch-rollback")
	node := mustCreateNode(t, st, model.NodeTypeNativeHy2, "batch-rollback")
	instance, err := st.CreateNodeInstance(model.NodeInstance{NodeID: node.ID, Host: "192.0.2.90"})
	if err != nil {
		t.Fatal(err)
	}
	records := make([]model.UsageRecord, 501)
	for i := range records {
		bundle, e := st.CreateConnectionBundle(testHysteriaBundle(user.ID, node.ID, fmt.Sprintf("batch-%d", i)))
		if e != nil {
			t.Fatal(e)
		}
		records[i] = model.UsageRecord{ConnectionID: bundle.Connection.ID, FromMS: 1, ToMS: 2, RXBytes: 1, TXBytes: 1}
	}
	last := records[len(records)-1].ConnectionID
	if _, err = st.exec(`insert into connection_usage_totals(connection_id,rx_bytes,tx_bytes,updated_at_ms) values(?,?,?,1)`, last, int64(0), int64(math.MaxInt64)); err != nil {
		t.Fatal(err)
	}
	// The second chunk overflows a counter (SQLite rejects its non-integer ACK,
	// PostgreSQL rejects the arithmetic). Neither the first chunk nor raw may survive.
	if _, _, err = st.ApplyUsageRecords(testUUID("batch-rollback"), instance.ID, records); err == nil {
		t.Fatal("overflow must reject the entire report")
	}
	var n int
	if err = st.queryRow(`select count(*) from usage_records where node_instance_id=? and request_id=?`, instance.ID, testUUID("batch-rollback")).Scan(&n); err != nil || n != 0 {
		t.Fatal("partial raw survived", n, err)
	}
	if err = st.queryRow(`select count(*) from connection_usage_totals t join connections c on c.id=t.connection_id where c.node_id=?`, node.ID).Scan(&n); err != nil || n != 1 {
		t.Fatal("partial totals survived", n, err)
	}
	var total int64
	if err = st.queryRow(`select tx_bytes from connection_usage_totals where connection_id=?`, last).Scan(&total); err != nil || total != math.MaxInt64 {
		t.Fatal("overflow changed existing total", total, err)
	}
	if _, err = st.exec(`update connection_usage_totals set tx_bytes=0 where connection_id=?`, last); err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		totals, duplicate, e := st.ApplyUsageRecords(testUUID("batch-rollback"), instance.ID, records)
		if e != nil || duplicate != (attempt == 1) || len(totals) != len(records) {
			t.Fatal(len(totals), duplicate, e)
		}
		for _, v := range totals {
			if v.TXBytes != 1 || v.RXBytes != 1 {
				t.Fatal(v)
			}
		}
	}
}

func testUsageRecordsAtomicity(t *testing.T, st *SQLStore) {
	t.Helper()
	user := mustCreateUser(t, st, "traffic-test")
	node := mustCreateNode(t, st, model.NodeTypeNativeHy2, "traffic-test")
	instance, err := st.CreateNodeInstance(model.NodeInstance{NodeID: node.ID, Host: "192.0.2.1"})
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := st.CreateConnectionBundle(testHysteriaBundle(user.ID, node.ID, "Traffic"))
	if err != nil {
		t.Fatal(err)
	}
	records := []model.UsageRecord{{ConnectionID: bundle.Connection.ID, FromMS: 100, ToMS: 200, RXBytes: 10, TXBytes: 20}}
	invalid := append(append([]model.UsageRecord{}, records...), model.UsageRecord{ConnectionID: testUUID("missing"), RXBytes: 1})
	if _, _, err := st.ApplyUsageRecords(testUUID("atomic-request"), instance.ID, invalid); err == nil {
		t.Fatal("invalid second record must reject the whole message")
	}
	var count int
	if err := st.queryRow(`select count(*) from usage_records where request_id = ?`, testUUID("atomic-request")).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial history survived rollback: count=%d err=%v", count, err)
	}
	if err := st.queryRow(`select count(*) from connection_usage_totals where connection_id = ?`, bundle.Connection.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial totals survived rollback: count=%d err=%v", count, err)
	}

	start := make(chan struct{})
	results := make(chan error, 8)
	for i := 0; i < cap(results); i++ {
		go func() {
			<-start
			totals, _, err := st.ApplyUsageRecords(testUUID("atomic-request"), instance.ID, records)
			if err == nil && (len(totals) != 1 || totals[0].RXBytes != 10 || totals[0].TXBytes != 20) {
				err = fmt.Errorf("unexpected totals after concurrent retry: %+v", totals)
			}
			results <- err
		}()
	}
	close(start)
	for i := 0; i < cap(results); i++ {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	otherInstance, err := st.CreateNodeInstance(model.NodeInstance{NodeID: node.ID, Host: "192.0.2.2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, duplicate, err := st.ApplyUsageRecords(testUUID("atomic-request"), otherInstance.ID, records); err != nil || duplicate {
		t.Fatalf("another instance owns an independent request: duplicate=%v err=%v", duplicate, err)
	}
	if _, _, err := st.ApplyUsageRecords(testUUID("empty-request"), instance.ID, nil); err == nil {
		t.Fatal("empty message cannot leave a deduplication record and must be rejected")
	}
}
