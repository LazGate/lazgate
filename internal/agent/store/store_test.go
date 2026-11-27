package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestOpenAppliesMigrations(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "agent.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	var applied int
	if err := st.db.QueryRow(`select is_applied from `+migrationTable+` where version_id = ?`, 1).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != 1 {
		t.Fatalf("expected migration 1 to be applied, got %d", applied)
	}

	if err := st.SetState(context.Background(), "key", "value"); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetState(context.Background(), "key")
	if err != nil {
		t.Fatal(err)
	}
	if got != "value" {
		t.Fatalf("expected stored state value, got %q", got)
	}

	rows, err := st.db.Query(`pragma table_info(connection_traffic_state)`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	columns := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, typ string
		var notNull, primaryKey int
		var defaultValue any
		if err := rows.Scan(&cid, &name, &typ, &notNull, &defaultValue, &primaryKey); err != nil {
			t.Fatal(err)
		}
		columns[name] = true
	}
	for _, name := range []string{"observed_rx_bytes", "observed_tx_bytes", "observed_ms", "invocation_id"} {
		if !columns[name] {
			t.Fatalf("connection_traffic_state column %q is missing", name)
		}
	}
}
