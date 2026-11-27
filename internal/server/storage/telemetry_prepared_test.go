package store

import (
	"fmt"
	"sync"
	"testing"
)

func TestTelemetryPreparedReuseAndBound(t *testing.T) {
	s := openTargetSQLite(t)
	first, cleanup, err := s.prepareTelemetry([]string{"select ?"})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	second, cleanup2, err := s.prepareTelemetry([]string{"select ?"})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup2()
	if first["select ?"] != second["select ?"] {
		t.Fatal("statement not reused")
	}
	for i := 0; i < telemetryStatementLimit+10; i++ {
		query := fmt.Sprintf("select %d", i)
		stmts, closeTemp, err := s.prepareTelemetry([]string{query})
		if err != nil {
			t.Fatal(err)
		}
		tx, err := s.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		var got int
		err = tx.Stmt(stmts[query]).QueryRow().Scan(&got)
		_ = tx.Rollback()
		closeTemp()
		if err != nil || got != i {
			t.Fatal(got, err)
		}
	}
	if len(s.telemetryStatements.items) != telemetryStatementLimit {
		t.Fatal("cache exceeded limit")
	}
	s.telemetryStatements.close()
	if _, cleanup, err := s.prepareTelemetry([]string{"select 1"}); err == nil {
		cleanup()
		t.Fatal("closed cache accepted prepare")
	}
}

func TestTelemetryPreparedConcurrent(t *testing.T) {
	s := openTargetSQLite(t)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, cleanup, err := s.prepareTelemetry([]string{"select ?"})
			if err != nil {
				t.Error(err)
				return
			}
			defer cleanup()
			tx, err := s.db.Begin()
			if err != nil {
				t.Error(err)
				return
			}
			defer tx.Rollback()
			var got int
			if err := tx.Stmt(p["select ?"]).QueryRow(42).Scan(&got); err != nil || got != 42 {
				t.Error(got, err)
			}
		}()
	}
	wg.Wait()
	if len(s.telemetryStatements.items) != 1 {
		t.Fatal("duplicate cached statements")
	}
}
