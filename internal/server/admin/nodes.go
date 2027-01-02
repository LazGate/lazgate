package admin

import (
	"context"
	"strings"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
)

type NodeOverview struct {
	Node           model.Node
	Instance       *model.NodeInstance
	InstallationID util.UUID
	Runtime        model.NodeRuntime
	OnlineCount    int
	Operation      *operations.Operation
	Installing     bool
}

func ReadNodes(ctx context.Context, st NodeStore, journal operations.OperationJournal) ([]NodeOverview, error) {
	active := map[util.UUID]operations.Operation{}
	if journal != nil {
		ops, err := journal.ListActiveOperations(ctx)
		if err != nil {
			return nil, err
		}
		for _, op := range ops {
			if op.FinishedAtMS == 0 || op.Kind == "release.vps" || op.Kind == "release.lazgate" {
				active[op.NodeID] = op
				for _, id := range op.RelatedNodeIDs {
					active[id] = op
				}
			}
		}
	}
	items := []NodeOverview{}
	instances, err := st.ListActiveNodeInstanceViews()
	if err != nil {
		return nil, err
	}
	byNode := map[util.UUID]model.NodeInstance{}
	for _, v := range instances {
		if _, ok := byNode[v.NodeID]; !ok {
			byNode[v.NodeID] = v
		}
	}
	installations := map[util.UUID]model.AgentInstallation{}
	for _, v := range st.ListAgentInstallations() {
		if v.Status == model.StatusActive {
			if _, ok := installations[v.NodeInstanceID]; !ok {
				installations[v.NodeInstanceID] = v
			}
		}
	}
	runtimes, err := st.ListNodeRuntimesChecked()
	if err != nil {
		return nil, err
	}
	byInstallation := map[util.UUID]model.NodeRuntime{}
	for _, v := range runtimes {
		byInstallation[v.AgentInstallationID] = v
	}
	counts, err := st.NodeOnlineCounts()
	if err != nil {
		return nil, err
	}
	for _, node := range st.ListNodes() {
		if node.Status == model.StatusDeleted {
			continue
		}
		item := NodeOverview{Node: node, Runtime: model.NodeRuntime{AgentStatus: "offline", ServiceStatus: "unknown"}}
		if instance, ok := byNode[node.ID]; ok {
			item.Instance = &instance
			if installation, ok := installations[instance.ID]; ok {
				item.InstallationID = installation.ID
				item.Runtime = CurrentRuntime(byInstallation[installation.ID], time.Now().UTC())
				if item.Runtime.AgentStatus == "online" {
					item.OnlineCount = counts[instance.ID]
				}
			}
		}
		if op, ok := active[node.ID]; ok {
			item.Operation = &op
			delete(active, node.ID)
		}
		items = append(items, item)
	}
	for _, op := range active {
		if !strings.HasSuffix(op.Kind, ".install") {
			continue
		}
		typ := model.NodeTypeNativeHy2
		if strings.HasPrefix(op.Kind, "shoes.") {
			typ = model.NodeTypeNativeShoes
		}
		if strings.HasPrefix(op.Kind, "amneziawg.") {
			typ = model.NodeTypeNativeAmneziaWG
		}
		items = append(items, NodeOverview{Node: model.Node{ID: op.NodeID, Name: op.NodeName, Type: typ, CreatedAt: time.UnixMilli(op.StartedAtMS)}, Operation: &op, Installing: true})
	}
	return items, nil
}
