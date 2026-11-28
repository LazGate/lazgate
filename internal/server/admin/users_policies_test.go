package admin

import (
	"context"
	"path/filepath"
	"testing"

	"laz/internal/common/util"
	"laz/internal/server/common/connections"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

type policyCreator struct{ calls int }

func (c *policyCreator) SelectEnrollmentNodes(ids []util.UUID) ([]model.Node, error) {
	nodes := []model.Node{}
	seen := map[util.UUID]bool{}
	for _, id := range ids {
		if !seen[id] {
			nodes = append(nodes, model.Node{ID: id})
			seen[id] = true
		}
	}
	return nodes, nil
}
func (c *policyCreator) CreateEnrollmentConnection(context.Context, model.Node, model.User, string, util.UUID) (connections.ConnectionResult, error) {
	c.calls++
	return connections.ConnectionResult{}, nil
}
func TestEnrollmentPolicyLimits(t *testing.T) {
	for _, tc := range []struct {
		name   string
		limit  int
		policy bool
		nodes  []util.UUID
		fail   bool
	}{
		{"no-policy", 0, false, nil, false},
		{"policy-without-servers", 2, true, nil, false},
		{"no-policy-node", 0, false, []util.UUID{userTestUUID("one")}, true},
		{"allowed", 1, true, []util.UUID{userTestUUID("one")}, false},
		{"over-limit", 1, true, []util.UUID{userTestUUID("one"), userTestUUID("two")}, true},
		{"forbidden", 2, true, []util.UUID{userTestUUID("other")}, true},
		{"zero", 0, true, []util.UUID{userTestUUID("one")}, true},
		{"unlimited", -1, true, []util.UUID{userTestUUID("one"), userTestUUID("two")}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			// Creation policy validation does not require provisioning a real VPN node.
			tag, err := st.CreatePolicyTag(model.PolicyTag{Name: "Policy", Slug: "policy", AllowedNodeIDs: []util.UUID{userTestUUID("one"), userTestUUID("two")}, ConnectionLimit: tc.limit})
			if err != nil {
				t.Fatal(err)
			}
			if tc.limit == 0 {
				tag.ConnectionLimit = 0
				if _, err = st.SaveAccessPolicy(model.PolicyTag{ID: tag.ID, Name: tag.Name, ConnectionLimit: 0}, nil); err != nil {
					t.Fatal(err)
				}
			}
			creator := &policyCreator{}
			service := NewUsers(st, creator)
			input := EnrollmentInput{Username: "test", ConnectionName: "Phone", NodeIDs: tc.nodes}
			if len(tc.nodes) == 0 {
				input.ConnectionName = ""
			}
			if tc.policy {
				input.PolicyIDs = []util.UUID{tag.ID}
			}
			result, err := service.Enroll(context.Background(), input)
			if tc.fail {
				if err == nil {
					t.Fatal("accepted invalid enrollment")
				}
				if len(st.ListUsers()) != 0 || creator.calls != 0 {
					t.Fatal("side effects before validation")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if creator.calls != len(tc.nodes) {
				t.Fatal(creator.calls)
			}
			if result.User.ID.IsZero() {
				t.Fatal("user missing")
			}
			if len(tc.nodes) == 0 {
				groups, e := st.ConnectionGroups(result.User.ID)
				if e != nil || len(groups) != 0 || len(result.Summary.Connections) != 0 {
					t.Fatal("empty enrollment created connections or groups", e)
				}
			}
		})
	}
}
