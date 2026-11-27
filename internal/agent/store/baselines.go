package store

import (
	"context"
	"database/sql"
	"encoding/hex"
	"strings"

	"laz/internal/common/util"
)

type baselineSQL struct {
	query string
	args  []any
}

func baselineQueries(snapshot TrafficSnapshot, invocation util.UUID) (reads, writes []baselineSQL) {
	for offset := 0; offset < len(snapshot.Records); offset += batchVariables {
		records := snapshot.Records[offset:min(offset+batchVariables, len(snapshot.Records))]
		args := make([]any, 0, len(records))
		for _, r := range records {
			args = append(args, r.ConnectionID)
		}
		marks, args := boundedIN(args)
		reads = append(reads, baselineSQL{
			"select connection_id,observed_rx_bytes,observed_tx_bytes,observed_ms,invocation_id from connection_traffic_state where connection_id in (" + marks + ")", args,
		})
	}
	// Exact power-of-two batches avoid duplicate keys in PostgreSQL UPSERTs,
	// bound the statement cache, and use at most 640 of the 900 allowed variables.
	for offset := 0; offset < len(snapshot.Records); {
		size := 1
		for size*2 <= batchVariables/5 && size*2 <= len(snapshot.Records)-offset {
			size *= 2
		}
		args := make([]any, 0, size*5)
		for _, r := range snapshot.Records[offset : offset+size] {
			args = append(args, r.ConnectionID, r.RXBytes, r.TXBytes, snapshot.CollectedMS, invocation)
		}
		writes = append(writes, baselineSQL{
			"insert into connection_traffic_state(connection_id,observed_rx_bytes,observed_tx_bytes,observed_ms,invocation_id) values " +
				strings.TrimSuffix(strings.Repeat("(?,?,?,?,?),", size), ",") +
				" on conflict(connection_id) do update set observed_rx_bytes=excluded.observed_rx_bytes,observed_tx_bytes=excluded.observed_tx_bytes,observed_ms=excluded.observed_ms,invocation_id=excluded.invocation_id", args,
		})
		offset += size
	}
	return
}

func (s *DB) readBaselines(ctx context.Context, tx *sql.Tx, statements map[string]*sql.Stmt, queries []baselineSQL) (map[util.UUID]ConnectionTrafficState, error) {
	out := make(map[util.UUID]ConnectionTrafficState)
	for _, q := range queries {
		rows, err := tx.StmtContext(ctx, statements[q.query]).QueryContext(ctx, s.sqlArgs(q.args...)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var v ConnectionTrafficState
			var invocation util.UUID
			if err = rows.Scan(strictUUID{&v.ConnectionID}, &v.ObservedRXBytes, &v.ObservedTXBytes, &v.ObservedMS, strictUUID{&invocation}); err != nil {
				rows.Close()
				return nil, err
			}
			v.InvocationID = hex.EncodeToString(invocation[:])
			out[v.ConnectionID] = v
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
