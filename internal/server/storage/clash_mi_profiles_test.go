package store

import (
	"laz/internal/server/subscriptions"
	"strings"
	"testing"

	"laz/internal/server/common/model"
)


func TestAmneziaCatalogUsesOnlyNonSecretProjection(t *testing.T) {
	st := openTargetSQLite(t)
	n := mustCreateNode(t, st, model.NodeTypeNativeAmneziaWG, "catalog")
	c := testAmneziaWGNodeConfig(n.ID)
	if _, err := st.CreateAmneziaWGNodeConfig(c); err != nil {
		t.Fatal(err)
	}
	if _, err := st.exec(`update amneziawg_node_configs set timings_json=? where node_id=?`, `{"RekeyTimeout":"(off)"}`, n.ID); err != nil {
		t.Fatal(err)
	}
	original := st.rebinder
	var queries []string
	st.rebinder = func(q string) string { queries = append(queries, q); return original(q) }
	choices, err := subscriptions.NewExporter(st).Catalog(n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(queries) != 2 {
		t.Fatalf("catalog reads %d queries, want 2", len(queries))
	}
	for _, q := range queries {
		for _, forbidden := range []string{"encrypted", "client_profiles", "materials", "select *"} {
			if strings.Contains(q, forbidden) {
				t.Fatal("catalog loaded unneeded data", forbidden)
			}
		}
	}
	for _, r := range choices {
		if r.Client == "clash-mi" || r.Client == "karing" || r.Client == "hiddify" {
			if !strings.Contains(r.UnavailableReason, "RekeyTimeout") {
				t.Fatal("missing concrete incompatibility")
			}
		} else if r.UnavailableReason != "" {
			t.Fatal("native export restricted")
		}
	}
}
