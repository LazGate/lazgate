package web

import (
	"encoding/json"
	"testing"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func TestUUIDConversionAndJSON(t *testing.T) {
	id := util.MustParse("ABCDEF01-2345-4678-9012-345678901234")
	item := ConnectionItem(model.Connection{ID: id, UserID: id, NodeID: id})
	raw, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"id", "user_id", "node_id"} {
		if fields[field] != id.String() {
			t.Fatalf("%s = %v", field, fields[field])
		}
	}
}
