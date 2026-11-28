package store

import (
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestApplicationSettingsPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.db")
	st, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetApplicationSettings(); !errors.Is(err, storageerrors.ErrNotFound) {
		t.Fatalf("missing settings: %v", err)
	}
	want := model.ApplicationSettings{Name: "Test", BlankPageHTML: "<h1>Hello</h1>", TelemetryRetentionDays: 14, AvailabilityRetentionDays: 30, TrafficRetentionDays: 30, TelemetryIntervalSeconds: 30, HeartbeatIntervalSeconds: 20}
	if err := st.SaveApplicationSettings(want); err != nil {
		t.Fatal(err)
	}
	want.Name = "Changed"
	if err := st.SaveApplicationSettings(want); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st, err = OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	got, err := st.GetApplicationSettings()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v err=%v", got, err)
	}
}

func TestAuditKeysetPaginationAndFilters(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "audit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	stamp := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	ids := []util.UUID{testUUID("a"), testUUID("b"), testUUID("c")}
	sortUUIDs(ids)
	for _, id := range ids {
		_, err := st.exec(`insert into audit_logs(id,actor,action,entity_type,entity_id,details,created_at) values(?,?,?,?,?,?,?)`, id, "owner", "update", "node", testUUID("n1"), "{}", ts(stamp))
		if err != nil {
			t.Fatal(err)
		}
	}
	q := model.AuditQuery{Actor: "owner", Action: "update", EntityType: "node", EntityID: testUUID("n1"), From: stamp, To: stamp, Limit: 2}
	first, err := st.QueryAuditLogs(q)
	if err != nil || len(first) != 2 || first[0].ID != ids[2] || first[1].ID != ids[1] {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	q.BeforeTime = first[1].CreatedAt
	q.BeforeID = first[1].ID
	second, err := st.QueryAuditLogs(q)
	if err != nil || len(second) != 1 || second[0].ID != ids[0] {
		t.Fatalf("second=%+v err=%v", second, err)
	}
	q.Actor = "other"
	empty, err := st.QueryAuditLogs(q)
	if err != nil || len(empty) != 0 {
		t.Fatalf("filter=%+v err=%v", empty, err)
	}
	if _, err := st.GetAuditLog(testUUID("missing")); !errors.Is(err, storageerrors.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestAccessPolicyAssignmentsAtomic(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "policies.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	user, err := st.CreateUser(model.User{Username: "one", DisplayName: "One"})
	if err != nil {
		t.Fatal(err)
	}
	node, err := st.CreateNode(model.Node{Name: "node", Type: model.NodeTypeNativeHy2})
	if err != nil {
		t.Fatal(err)
	}
	policy, err := st.SaveAccessPolicy(model.PolicyTag{Name: "Original", AllowedNodeIDs: []util.UUID{node.ID}, ConnectionLimit: 0}, []util.UUID{user.ID})
	if err != nil {
		t.Fatal(err)
	}
	if policy.ConnectionLimit != 0 {
		t.Fatal("zero limit must remain zero")
	}
	policy.Name = "Invalid"
	if _, err := st.SaveAccessPolicy(policy, []util.UUID{user.ID, testUUID("missing")}); !errors.Is(err, storageerrors.ErrNotFound) {
		t.Fatalf("invalid assignment: %v", err)
	}
	tags := st.ListUserPolicyTags(user.ID)
	if len(tags) != 1 {
		t.Fatalf("lost assignments: %+v", tags)
	}
	stored := st.ListPolicyTags()
	for _, item := range stored {
		if item.ID == policy.ID && item.Name != "Original" {
			t.Fatalf("partial update: %+v", item)
		}
	}
	policy.Name = "Updated"
	policy.ConnectionLimit = -1
	if _, err := st.SaveAccessPolicy(policy, nil); err != nil {
		t.Fatal(err)
	}
	if tags := st.ListUserPolicyTags(user.ID); len(tags) != 0 {
		t.Fatalf("stale assignments: %+v", tags)
	}
	if err := st.DeleteAccessPolicy(policy.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveAccessPolicy(policy, []util.UUID{user.ID}); !errors.Is(err, storageerrors.ErrNotFound) {
		t.Fatalf("resurrected deleted policy: %v", err)
	}
	if err := st.DeleteAccessPolicy(policy.ID); !errors.Is(err, storageerrors.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestUserPolicyCreationAndReplacement(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "user-policies.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p1, err := st.SaveAccessPolicy(model.PolicyTag{Name: "One", ConnectionLimit: 2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := st.SaveAccessPolicy(model.PolicyTag{Name: "Two", ConnectionLimit: 5}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateUserWithPolicies(model.User{Username: "invalid"}, []util.UUID{p1.ID, testUUID("missing")}); err == nil {
		t.Fatal("accepted unknown policy")
	}
	if len(st.ListUsers()) != 0 {
		t.Fatal("user persisted despite failed assignment")
	}
	user, err := st.CreateUserWithPolicies(model.User{Username: "valid"}, []util.UUID{p1.ID, p2.ID, p1.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(st.ListUserPolicyTags(user.ID)) != 2 {
		t.Fatal("policies not saved or duplicated")
	}
	if err := st.SetUserPolicies(user.ID, []util.UUID{p1.ID, testUUID("missing")}); err == nil {
		t.Fatal("accepted invalid replacement")
	}
	if len(st.ListUserPolicyTags(user.ID)) != 2 {
		t.Fatal("assignments lost after failed replacement")
	}
	if err := st.SetUserPolicies(user.ID, []util.UUID{p2.ID}); err != nil {
		t.Fatal(err)
	}
	tags := st.ListUserPolicyTags(user.ID)
	if len(tags) != 1 || tags[0].TagID != p2.ID {
		t.Fatalf("replacement: %+v", tags)
	}
	if err := st.SetUserPolicies(user.ID, []util.UUID{}); err != nil {
		t.Fatal(err)
	}
	if len(st.ListUserPolicyTags(user.ID)) != 0 {
		t.Fatal("assignments not removed")
	}
	if _, err := st.UpdateUserStatus(user.ID, model.UserStatusDeleted); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserPolicies(user.ID, []util.UUID{p1.ID}); !errors.Is(err, storageerrors.ErrNotFound) {
		t.Fatal("deleted user editable", err)
	}
}
