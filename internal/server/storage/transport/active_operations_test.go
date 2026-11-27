package transport

import (
	"laz/internal/common/util"
	"testing"
)

func TestActiveOperationsNotLimitedByHistoryPage(t *testing.T) {
	_, s := newTestStores(t)
	for i := 0; i < 205; i++ {
		_, err := s.exec(t.Context(), `insert into server_operations(id,node_id,node_name,kind,initiator,state,current_step,current_message_id,started_at_ms,finished_at_ms) values(?,?,?,?,?,?,?,?,?,?)`, util.New(), util.New(), "node", "hysteria2.update", util.New(), "done", "done", util.New(), i, 1)
		if err != nil {
			t.Fatal(err)
		}
	}
	id := util.New()
	_, err := s.exec(t.Context(), `insert into server_operations(id,node_id,node_name,kind,initiator,state,current_step,current_message_id,started_at_ms) values(?,?,?,?,?,?,?,?,?)`, id, util.New(), "active", "hysteria2.update", util.New(), "running", "check", util.New(), 0)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListActiveOperations(t.Context())
	if err != nil || len(rows) != 1 || rows[0].ID != id {
		t.Fatal(rows, err)
	}
}
