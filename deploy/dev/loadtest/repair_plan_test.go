package main

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"testing"
	"time"
)

// Read-only diagnosis on a stopped disposable fixture, outside load windows.
func BenchmarkTelemetryRepairPlan(b *testing.B) {
	path := os.Getenv("LAZ_TEST_AGENT_REPAIR_DB")
	if path == "" {
		b.Skip("set LAZ_TEST_AGENT_REPAIR_DB to a stopped fixture")
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&immutable=1"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	cutoff := time.Now().Add(-14 * 24 * time.Hour).UnixMilli()
	var expected int64
	if err := db.QueryRow("select min(repair_at_ms) from telemetry_reports where observed_ms>?", cutoff).Scan(&expected); err != nil {
		b.Fatal(err)
	}
	for _, variant := range []struct{ name, query string }{
		{"Before", "select repair_at_ms from telemetry_reports where observed_ms>? order by repair_at_ms,id limit 1"},
		{"RepairIndex", "select repair_at_ms from telemetry_reports indexed by telemetry_reports_repair where observed_ms>? order by repair_at_ms,id limit 1"},
	} {
		b.Run(variant.name, func(b *testing.B) {
			rows, err := db.QueryContext(context.Background(), "explain query plan "+variant.query, cutoff)
			if err != nil {
				b.Fatal(err)
			}
			for rows.Next() {
				var id, parent, unused int
				var detail string
				if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
					b.Fatal(err)
				}
				b.Log(detail)
			}
			if err := rows.Err(); err != nil {
				b.Fatal(err)
			}
			rows.Close()
			stmt, err := db.Prepare(variant.query)
			if err != nil {
				b.Fatal(err)
			}
			defer stmt.Close()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				var at int64
				if err := stmt.QueryRow(cutoff).Scan(&at); err != nil {
					b.Fatal(err)
				}
				if at != expected {
					b.Fatalf("repair time %d, expected %d", at, expected)
				}
			}
		})
	}
}
