package store

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

func TestClientProfilesAreScopedAndSelfContained(t *testing.T) {
	testClientProfilesAreScopedAndSelfContained(t, openTargetSQLite(t))
}
func testClientProfilesAreScopedAndSelfContained(t *testing.T, st *SQLStore) {
	t.Helper()
	original, err := st.GetClientProfile("happ", "all")
	if err != nil {
		t.Fatal(err)
	}
	other := model.RoutingConfig{Version: 1, Default: model.RouteBlock, Rules: []model.RoutingRule{{Match: model.MatchDomain, Value: "example.com", Action: model.RouteVPN}}}
	config, _ := json.Marshal(other)
	_, err = st.exec(`insert into client_profiles(id,group_id,client,slug,name,description,status,config_json,created_at,updated_at) values(?,?,?,?,?,?,?,?,?,?)`, util.New(), original.GroupID, "test-client", original.Slug, original.Name, "Other client", model.StatusActive, string(config), ts(time.Now()), ts(time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.exec(`update profile_groups set name=?,slug=? where id=?`, "Group renamed", "group-only-rename", original.GroupID); err != nil {
		t.Fatal(err)
	}
	rebinder := st.rebinder
	count := 0
	st.rebinder = func(query string) string {
		count++
		if strings.Contains(strings.ToLower(query), "join") || strings.Contains(query, "profile_groups") {
			t.Fatal("export lookup depends on group")
		}
		return rebinder(query)
	}
	selected, err := st.GetClientProfile("test-client", "all")
	st.rebinder = rebinder
	if err != nil || count != 1 || !reflect.DeepEqual(selected.Config, other) || selected.Name != original.Name {
		t.Fatal("incorrect client lookup", count, err)
	}
	happ, err := st.GetClientProfile("happ", "all")
	if err != nil || !reflect.DeepEqual(happ.Config, original.Config) || happ.Slug != "all" {
		t.Fatal("cross-client inheritance", err)
	}
	rows, err := st.ListClientProfiles("test-client")
	if err != nil || len(rows) != 1 || rows[0].Config.Version != 0 {
		t.Fatal("metadata loads config or other clients", err)
	}
	if _, err = st.GetClientProfile("missing-client", "all"); !errors.Is(err, storageerrors.ErrNotFound) {
		t.Fatal("fell back to another client", err)
	}
	if _, err = st.exec(`update client_profiles set status=? where client=?`, model.StatusDeleted, "test-client"); err != nil {
		t.Fatal(err)
	}
	if _, err = st.GetClientProfile("test-client", "all"); !errors.Is(err, storageerrors.ErrNotFound) {
		t.Fatal("inactive profile exported", err)
	}
	// Restore the group for other shared storage test scenarios.
	if _, err = st.exec(`update profile_groups set name=?,slug=? where id=?`, original.Name, original.Slug, original.GroupID); err != nil {
		t.Fatal(err)
	}
}
