package admin

import (
	"context"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/problems"
	"laz/internal/server/common/tasks"
	"time"
)

type ProblemNodeStore interface {
	ListNodeInstanceStates() ([]model.NodeInstance, error)
	ListNodeRuntimesChecked() ([]model.NodeRuntime, error)
	GetNode(util.UUID) (model.Node, error)
}

func MonitorProblems(ctx context.Context, nodes ProblemNodeStore, journal problems.Store) {
	tracker := tasks.FromContext(ctx)
	for ctx.Err() == nil {
		tracker.Begin(tasks.NodeMonitor)
		err := CheckNodeProblems(ctx, nodes, journal, time.Now())
		tracker.End(tasks.NodeMonitor, err)
		problems.Task(ctx, journal, "node_monitor", err)
		tracker.Schedule(tasks.NodeMonitor, time.Now().Add(20*time.Second))
		timer := time.NewTimer(20 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func CheckNodeProblems(ctx context.Context, nodes ProblemNodeStore, journal problems.Store, now time.Time) error {
	instances, err := nodes.ListNodeInstanceStates()
	if err != nil {
		return err
	}
	runtimes, err := nodes.ListNodeRuntimesChecked()
	if err != nil {
		return err
	}
	latest := map[util.UUID]model.NodeRuntime{}
	for _, rt := range runtimes {
		old, ok := latest[rt.NodeInstanceID]
		if !ok || rt.UpdatedAt.After(old.UpdatedAt) {
			latest[rt.NodeInstanceID] = rt
		}
	}
	for _, instance := range instances {
		node, err := nodes.GetNode(instance.NodeID)
		if err != nil {
			return err
		}
		connectionKey, vpnKey := "connection:"+instance.ID.String(), "vpn:"+instance.ID.String()
		if node.Status != model.StatusActive || instance.Status != model.StatusActive {
			for _, key := range []string{connectionKey, vpnKey} {
				if err := journal.ResolveProblem(ctx, key, "monitoring_disabled"); err != nil {
					return err
				}
			}
			continue
		}
		rt := latest[instance.ID]
		last := rt.LastHeartbeatAt
		if last.IsZero() {
			last = instance.CreatedAt
		}
		if now.Sub(last) > rt.HeartbeatFreshness() {
			if err := journal.ReportProblem(ctx, problems.Observation{Key: connectionKey, Kind: problems.Connection, Subject: node.Name, NodeID: node.ID, Condition: true}); err != nil {
				return err
			}
			continue // A lost connection does not prove the VPN service stopped or recovered.
		}
		if rt.LastHeartbeatAt.IsZero() {
			continue
		}
		if err := journal.ResolveProblem(ctx, connectionKey, "connection_restored"); err != nil {
			return err
		}
		if rt.ServiceStatus == "active" {
			if err := journal.ResolveProblem(ctx, vpnKey, "vpn_active"); err != nil {
				return err
			}
		} else if rt.ServiceStatus != "" && rt.ServiceStatus != "unknown" {
			if err := journal.ReportProblem(ctx, problems.Observation{Key: vpnKey, Kind: problems.VPN, Subject: node.Name, NodeID: node.ID, Detail: rt.ServiceStatus, Condition: true}); err != nil {
				return err
			}
		}
	}
	return nil
}
