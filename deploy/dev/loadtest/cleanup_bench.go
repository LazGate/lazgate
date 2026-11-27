package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"
)

// Run only on a stopped disposable fixture. Commit mode intentionally deletes
// fixture rows and must run after all workload measurements.
func cleanupBench(root string, commit bool) {
	db, err := sql.Open("sqlite", filepath.Join(root, "server", "laz.db"))
	check(err)
	defer db.Close()
	q := `delete from usage_records where (node_instance_id,request_id,connection_id) in (select node_instance_id,request_id,connection_id from usage_records where aggregated=true and received_at_ms<? order by received_at_ms,node_instance_id,request_id,connection_id limit ?)`
	for _, size := range []int{500, 1000, 2000} {
		for run := 0; run < 3; run++ {
			tx, e := db.Begin()
			check(e)
			start := time.Now()
			result, e := tx.Exec(q, time.Now().UnixMilli(), size)
			check(e)
			n, e := result.RowsAffected()
			check(e)
			if commit {
				check(tx.Commit())
			} else {
				check(tx.Rollback())
			}
			raw, _ := json.Marshal(map[string]any{"batch": size, "run": run, "rows": n, "commit": commit, "transaction_seconds": time.Since(start).Seconds()})
			fmt.Println(string(raw))
		}
	}
}
