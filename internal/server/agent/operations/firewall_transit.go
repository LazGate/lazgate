package operations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

const FirewallTransitReconcile = "firewall.transit.reconcile"

type FirewallTransitCheck func(context.Context, util.UUID, bool) (bool, error)

// FirewallTransitMonitor observes routing changes and admits reconciliation
// through the same journal and node locks used by settings and releases.
type FirewallTransitMonitor struct {
	Journal OperationJournal
	Nodes   func() []model.Node
	GetNode func(util.UUID) (model.Node, error)
	Checks  map[model.NodeType]FirewallTransitCheck
	Logger  *slog.Logger
}

type firewallTransitPayload struct {
	OperationID util.UUID `json:"operation_id"`
	NodeID      util.UUID `json:"node_id"`
}

func (m FirewallTransitMonitor) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	// Suppress duplicate failure entries and give unchanged unavailable routes
	// time to recover. The state of the rules is always read from the host.
	lastAttempt := make(map[util.UUID]time.Time)
	for {
		m.sweep(ctx, lastAttempt)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (m FirewallTransitMonitor) sweep(ctx context.Context, lastAttempt map[util.UUID]time.Time) {
	for id, when := range lastAttempt {
		if time.Since(when) > 5*time.Minute {
			delete(lastAttempt, id)
		}
	}
	for _, node := range m.Nodes() {
		if ctx.Err() != nil {
			return
		}
		check := m.Checks[node.Type]
		if check == nil || node.Status != model.StatusActive {
			continue
		}
		if _, attempted := lastAttempt[node.ID]; attempted {
			continue
		}
		if _, err := m.Journal.ActiveOperation(ctx, node.ID); !errors.Is(err, storageerrors.ErrNotFound) {
			if err != nil {
				m.Logger.Warn("could not check node operation before UFW reconciliation", "node", node.ID, "error", err)
			}
			continue
		}
		probe, cancel := context.WithTimeout(ctx, 10*time.Second)
		changed, err := check(probe, node.ID, false)
		cancel()
		if err != nil {
			lastAttempt[node.ID] = time.Now()
			m.Logger.Warn("could not observe UFW transit", "node", node.ID, "error", err)
			continue
		}
		if !changed {
			continue
		}
		payload := firewallTransitPayload{OperationID: util.New(), NodeID: node.ID}
		raw, _ := json.Marshal(payload)
		op := Operation{ID: payload.OperationID, NodeID: node.ID, NodeName: node.Name, Kind: FirewallTransitReconcile, Initiator: queue.ServerActorID}
		first := queue.Message{ID: payload.OperationID.Derive(FirewallTransitReconcile), ActorID: queue.ServerActorID,
			Type: FirewallTransitReconcile, Payload: raw, Status: queue.StatusPending, ExpirationBase: time.Now().UTC()}
		err = m.Journal.StartOperation(ctx, op, "node:"+node.ID.String(), first)
		if errors.Is(err, ErrOperationBusy) {
			continue
		}
		lastAttempt[node.ID] = time.Now()
		if err != nil {
			m.Logger.Warn("could not journal UFW transit reconciliation", "node", node.ID, "error", err)
		}
	}
}

func (m FirewallTransitMonitor) Handle(ctx context.Context, msg queue.Message) (Result, error) {
	var payload firewallTransitPayload
	if err := json.Unmarshal(msg.Payload, &payload); err != nil || payload.OperationID.IsZero() || payload.NodeID.IsZero() {
		return Result{Status: queue.StatusFailed, PublicReason: "Некорректная операция актуализации UFW"}, nil
	}
	node, err := m.GetNode(payload.NodeID)
	if err != nil {
		return Result{}, err
	}
	check := m.Checks[node.Type]
	if check == nil {
		return Result{}, fmt.Errorf("UFW transit reconciliation unavailable for %s", node.Type)
	}
	if node.Status != model.StatusActive {
		return Result{Status: queue.StatusApplied}, nil
	}
	_, err = check(ctx, node.ID, true)
	if err != nil {
		return Result{Status: queue.StatusFailed, PublicReason: err.Error()}, nil
	}
	return Result{ConfigurationEvidence: map[string]any{"reconcile_transit": "done"}, Status: queue.StatusApplied}, nil
}
