package admin_test

import (
	"context"
	"errors"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	admin "laz/internal/server/admin"
	"laz/internal/server/common/model"
	"laz/internal/server/common/problems"
	"laz/internal/server/storage/transport"
	"path/filepath"
	"testing"
	"time"
)

type problemNodes struct {
	node     model.Node
	instance model.NodeInstance
	runtime  model.NodeRuntime
	err      error
}

func (n *problemNodes) ListNodeInstanceStates() ([]model.NodeInstance, error) {
	return []model.NodeInstance{n.instance}, nil
}
func (n *problemNodes) ListNodeRuntimesChecked() ([]model.NodeRuntime, error) {
	return []model.NodeRuntime{n.runtime}, n.err
}
func (n *problemNodes) GetNode(util.UUID) (model.Node, error) { return n.node, nil }
func TestProblemMonitoringBothProtocols(t *testing.T) {
	for _, protocol := range []model.NodeType{model.NodeTypeNativeHy2, model.NodeTypeNativeAmneziaWG} {
		t.Run(string(protocol), func(t *testing.T) {
			q, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "queue.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer q.Close()
			st, err := transport.New(q, "")
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			now := time.Now()
			nodes := &problemNodes{node: model.Node{ID: util.New(), Name: "vpn", Type: protocol, Status: model.StatusActive}, instance: model.NodeInstance{ID: util.New(), Status: model.StatusActive, CreatedAt: now.Add(-time.Hour)}}
			nodes.instance.NodeID = nodes.node.ID
			nodes.runtime = model.NodeRuntime{NodeInstanceID: nodes.instance.ID, AgentInstallationID: util.New(), LastHeartbeatAt: now.Add(-time.Minute * 2), ServiceStatus: "active"}
			check := func() {
				t.Helper()
				if err := admin.CheckNodeProblems(ctx, nodes, st, now); err != nil {
					t.Fatal(err)
				}
			}
			check()
			check()
			items, _, _ := st.ListProblems(ctx, problems.Active, 0)
			if len(items) != 1 || items[0].Kind != problems.Connection || items[0].Count != 1 {
				t.Fatalf("offline: %+v", items)
			}
			nodes.runtime.LastHeartbeatAt = now
			nodes.runtime.ServiceStatus = "failed"
			check()
			items, _, _ = st.ListProblems(ctx, problems.Active, 0)
			if len(items) != 1 || items[0].Kind != problems.VPN {
				t.Fatalf("VPN: %+v", items)
			}
			nodes.runtime.ServiceStatus = "active"
			nodes.err = errors.New("read failed")
			if err := admin.CheckNodeProblems(ctx, nodes, st, now); err == nil {
				t.Fatal("read error lost")
			}
			items, _, _ = st.ListProblems(ctx, problems.Active, 0)
			if len(items) != 1 {
				t.Fatal("DB failure incorrectly resolved an issue")
			}
			nodes.err = nil
			check()
			items, _, _ = st.ListProblems(ctx, problems.Active, 0)
			if len(items) != 0 {
				t.Fatal("recovery not recorded")
			}
		})
	}
}
