package store

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"testing"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

// Opt-in, isolated temporary SQLite database; never touches a running instance.
func TestTelemetryScale(t *testing.T) {
	raw := os.Getenv("LAZ_TELEMETRY_SCALE_ROWS")
	if raw == "" {
		t.Skip("set LAZ_TELEMETRY_SCALE_ROWS, e.g. 1000000")
	}
	count, err := strconv.Atoi(raw)
	if err != nil || count < 100 || count > 10000000 {
		t.Fatal("rows must be 100..10000000")
	}
	st := openTargetSQLite(t)
	if _, err := st.exec(`create table scale_connections(n integer primary key, connection_id blob, instance_id blob)`); err != nil {
		t.Fatal(err)
	}
	user := mustCreateUser(t, st, "scale-user")
	var firstInstance, firstConnection util.UUID
	for nodeIndex := 0; nodeIndex < 10; nodeIndex++ {
		n := mustCreateNode(t, st, model.NodeTypeNativeHy2, fmt.Sprintf("scale-node-%d", nodeIndex))
		instance, err := st.CreateNodeInstance(model.NodeInstance{NodeID: n.ID, Host: fmt.Sprintf("192.0.2.%d", nodeIndex+1)})
		if err != nil {
			t.Fatal(err)
		}
		for c := 0; c < 10; c++ {
			b, err := st.CreateConnectionBundle(testHysteriaBundle(user.ID, n.ID, fmt.Sprintf("Connection-%d", c)))
			if err != nil {
				t.Fatal(err)
			}
			if firstConnection.IsZero() {
				firstConnection = b.Connection.ID
				firstInstance = instance.ID
			}
			if _, err := st.exec(`insert into scale_connections(n,connection_id,instance_id) values(?,?,?)`, nodeIndex*10+c, b.Connection.ID, instance.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	from := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	span := int64(30 * 24 * time.Hour / time.Millisecond)
	to := from + span + 1
	started := time.Now()
	_, err = st.exec(`with recursive seq(n) as (select 1 union all select n+1 from seq where n<?)
 insert into usage_records(request_id,connection_id,node_instance_id,from_ms,to_ms,received_at_ms,tx_bytes,rx_bytes)
 select randomblob(16),c.connection_id,c.instance_id,
 cast(? as bigint)+seq.n*cast(? as bigint)/cast(? as bigint),cast(? as bigint)+seq.n*cast(? as bigint)/cast(? as bigint)+1,?,1024,2048
 from seq join scale_connections c on c.n=(seq.n % 100)`, count, from, span, count, from, span, count, to)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("seed: records=%d nodes=10 connections=100 duration=%s", count, time.Since(started))
	if _, err := st.exec(`insert into connection_usage_totals(connection_id,tx_bytes,rx_bytes,updated_at_ms) select connection_id,sum(tx_bytes),sum(rx_bytes),? from usage_records group by connection_id`, to); err != nil {
		t.Fatal(err)
	}
	if _, err := st.exec("analyze"); err != nil {
		t.Fatal(err)
	}
	measure := func(name string, fn func() int) {
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		rows := fn()
		elapsed := time.Since(start)
		runtime.ReadMemStats(&after)
		t.Logf("%s: rows=%d time=%s Go_alloc=%.2f_MiB", name, rows, elapsed, float64(after.TotalAlloc-before.TotalAlloc)/(1024*1024))
	}
	measure("old_raw_limit_200000", func() int { return len(st.ListUsageRecordsRange(from, to, 200000)) })
	query := func(start, bucket int64, conn, instance bool) int {
		level := "hour"
		if bucket >= 86400000 {
			level = "day"
		}
		rows, err := st.AggregateUsage(start, to, level)
		if err != nil {
			t.Fatal(err)
		}
		if start == from {
			var total int64
			for _, r := range rows {
				total += r.TXBytes + r.RXBytes
			}
			if total != int64(count)*3072 {
				t.Fatalf("incorrect total: %d", total)
			}
		}
		return len(rows)
	}
	measure("summary_30d", func() int { return query(from, 0, false, false) })
	measure("chart_30d", func() int { return query(from, 86400000, false, false) })
	measure("node_charts_30d", func() int { return query(from, 86400000, false, true) })
	measure("connection_totals_30d", func() int { return query(from, 0, true, false) })
	measure("summary_24h", func() int { return query(to-86400000, 0, false, false) })
	measure("node_today", func() int {
		r, err := st.NodeUsageSummary(firstInstance, to-86400000, to, "traffic")
		if err != nil {
			t.Fatal(err)
		}
		return len(r.Hourly)
	})
	measure("user_today", func() int {
		r, err := st.UserTelemetry(user.ID, to-86400000, to, true)
		if err != nil {
			t.Fatal(err)
		}
		return len(r.Hourly)
	})
	if err := st.InitializeTelemetry("UTC"); err != nil {
		t.Fatal(err)
	}
	maintenanceStart := time.Now()
	for passes := 0; ; passes++ {
		if passes > count {
			t.Fatal("maintenance did not converge")
		}
		n, err := st.AggregateTelemetryBatch(context.Background(), time.UnixMilli(to).Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			break
		}
	}
	t.Logf("background rollup: %s", time.Since(maintenanceStart))
	measure("daily_after_rollup", func() int { return query(from, 86400000, false, false) })
	measure("apply_and_ack", func() int {
		r, _, err := st.ApplyUsageRecords(testUUID("scale-new-request"), firstInstance, []model.UsageRecord{{ConnectionID: firstConnection, FromMS: to, ToMS: to + 1, TXBytes: 1}})
		if err != nil {
			t.Fatal(err)
		}
		return len(r)
	})
	// Demonstrate the retention constraint only inside this disposable database.
	var beforeDelete, afterDelete int64
	if err := st.queryRow("select tx_bytes from connection_usage_totals where connection_id=?", firstConnection).Scan(&beforeDelete); err != nil {
		t.Fatal(err)
	}
	if _, err := st.exec("delete from usage_records where request_id=?", testUUID("scale-new-request")); err != nil {
		t.Fatal(err)
	}
	if err := st.queryRow("select tx_bytes from connection_usage_totals where connection_id=?", firstConnection).Scan(&afterDelete); err != nil {
		t.Fatal(err)
	}
	if beforeDelete != afterDelete {
		t.Fatal("history removal damaged lifetime total")
	}
	replayed, duplicate, err := st.ApplyUsageRecords(testUUID("scale-new-request"), firstInstance, []model.UsageRecord{{ConnectionID: firstConnection, FromMS: to, ToMS: to + 1, TXBytes: 1}})
	if err != nil || duplicate || len(replayed) != 1 || replayed[0].TXBytes != beforeDelete+1 {
		t.Fatalf("retention experiment changed: %+v duplicate=%v err=%v", replayed, duplicate, err)
	}
	t.Log("accepted retention risk: lifetime total survives DELETE, but replay after deleting receipt is charged again")
	var pages, size int64
	if err := st.queryRow("pragma page_count").Scan(&pages); err != nil {
		t.Fatal(err)
	}
	if err := st.queryRow("pragma page_size").Scan(&size); err != nil {
		t.Fatal(err)
	}
	t.Logf("SQLite allocated: %.2f_MiB", float64(pages*size)/(1024*1024))
	for _, q := range []string{
		fmt.Sprintf(`select sum(tx_bytes) from usage_records where to_ms>%d and from_ms<%d`, to-86400000, to),
		`select sum(tx_bytes) from usage_records where node_instance_id='n' and to_ms>1 and from_ms<2`,
		`select sum(tx_bytes) from usage_records where connection_id='c' and to_ms>1 and from_ms<2`,
	} {
		rows, err := st.query("explain query plan " + q)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var a, b, c int
			var detail string
			if err := rows.Scan(&a, &b, &c, &detail); err != nil {
				t.Fatal(err)
			}
			t.Log(detail)
		}
		rows.Close()
	}
}
