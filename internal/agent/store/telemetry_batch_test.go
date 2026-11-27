package store

import (
	"context"
	"testing"
	"time"

	"laz/internal/common/util"
)

func TestTelemetryBatchPersistence(t *testing.T) {
	for _, postgres := range []bool{false, true} {
		name := "SQLite"
		if postgres {
			name = "Postgres"
		}
		t.Run(name, func(t *testing.T) {
			s := optimizedStore(t, postgres)
			ctx := context.Background()
			ids := []util.UUID{util.New(), util.New()}
			now := time.Now().UnixMilli()
			for _, id := range ids {
				if _, err := s.exec(ctx, `insert into telemetry_reports(id,type,payload,observed_ms,repair_at_ms) values(?,?,?,?,?)`, id, "vpn_state", []byte{1}, now, 0); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.DeferTelemetryRepairs(ctx, ids, now+60000); err != nil {
				t.Fatal(err)
			}
			rows, err := s.ListTelemetryReports(ctx, now, 100)
			if err != nil || len(rows) != 0 {
				t.Fatalf("due=%v err=%v", rows, err)
			}
			if err := s.DeleteTelemetryReports(ctx, []util.UUID{ids[0], {}}); err == nil {
				t.Fatal("invalid ID accepted")
			}
			rows, err = s.ListTelemetryReports(ctx, now+60000, 100)
			if err != nil || len(rows) != 2 {
				t.Fatalf("partial deletion: %v %v", rows, err)
			}
			if err = s.DeleteTelemetryReports(ctx, ids); err != nil {
				t.Fatal(err)
			}
			rows, err = s.ListTelemetryReports(ctx, now+60000, 100)
			if err != nil || len(rows) != 0 {
				t.Fatalf("remaining=%v err=%v", rows, err)
			}
		})
	}
}
