package ddns

import (
	"context"
	"errors"
	"laz/internal/common/util"
	"time"
)

type RecoveryStore interface {
	NodeDDNSPlan(context.Context, util.UUID) (*Plan, error)
}

// RecoveryPreview reads the exact current state for the original node/name/IPs.
// It grants no write permission and does not change the active operation's plan.
func (s *Service) RecoveryPreview(ctx context.Context, node, operation util.UUID) (Plan, error) {
	mutations.Lock()
	defer mutations.Unlock()
	rs, ok := s.store.(RecoveryStore)
	if !ok {
		return Plan{}, ErrNotFound
	}
	active, err := rs.NodeDDNSPlan(ctx, node)
	if err != nil {
		return Plan{}, err
	}
	if active == nil || active.Remove || active.OperationID != operation || operation.IsZero() {
		return Plan{}, errors.New("DDNS: нет незавершённого плана установки для этой ноды")
	}
	in := Installation{EntryID: active.EntryID, Subdomain: active.Subdomain, IPMode: "dual"}
	for _, r := range active.Desired {
		if r.Type == "A" {
			in.IPv4 = r.Value
		} else if r.Type == "AAAA" {
			in.IPv6 = r.Value
		}
	}
	if in.IPv4 == "" {
		in.IPMode = "v6"
	} else if in.IPv6 == "" {
		in.IPMode = "v4"
	}
	p, err := s.Preview(ctx, &in)
	if err != nil {
		return Plan{}, err
	}
	p.RecoveryRevision = len(active.Revisions)
	p.NodeID = node
	p.ReplacesID = active.ID
	p.Target = active.Target
	return p, s.store.(PlanStore).SaveDDNSPlan(ctx, p)
}

// ConfirmRecovery changes only the durable plan, never DNS. The queued step
// retains its original PlanID and must re-read again when it resumes.
func (s *Service) ConfirmRecovery(ctx context.Context, node, operation, id util.UUID) error {
	mutations.Lock()
	defer mutations.Unlock()
	ps, ok := s.store.(PlanStore)
	if !ok {
		return ErrNotFound
	}
	preview, err := ps.GetDDNSPlan(ctx, id)
	if err != nil {
		return err
	}
	if preview.Started || preview.NodeID != node || preview.ReplacesID.IsZero() || time.Since(preview.ObservedAt) > 180*time.Second {
		return ErrPlanChanged
	}
	active, err := ps.ActiveDDNSPlan(ctx, preview.Name, node)
	if err != nil {
		return err
	}
	if active == nil || active.OperationID != operation || operation.IsZero() || len(active.Revisions) != preview.RecoveryRevision || active.ID != preview.ReplacesID || active.EntryID != preview.EntryID || active.Provider != preview.Provider || active.Zone != preview.Zone || active.Remove || !sameRecords(active.Desired, preview.Desired) {
		return ErrPlanChanged
	}
	if hs, ok := s.store.(EditableHostStore); ok {
		h, err := hs.GetDDNSHost(ctx, preview.Name)
		if err != nil {
			return err
		}
		if h != nil && (h.NodeID != node || h.EntryID != preview.EntryID) {
			return ErrOccupied
		}
	}
	e, err := s.store.GetDDNS(ctx, preview.EntryID)
	if err != nil {
		return err
	}
	rows, err := s.providers[e.Provider].(RecordProvider).Records(ctx, e, preview.Subdomain)
	if err != nil {
		return err
	}
	actual, _, err := addressRecords(rows)
	if err != nil {
		return err
	}
	if !sameRecords(actual, preview.Initial) {
		return ErrPlanChanged
	}
	if len(active.Revisions) >= 32 {
		return errors.New("DDNS: достигнут предел пересмотров плана; проверьте конкурирующее изменение DNS")
	}
	active.Revisions = append(active.Revisions, PlanRevision{ObservedAt: active.ObservedAt, Initial: active.Initial, Actions: active.Actions, Next: active.Next, Pending: active.Pending})
	active.Initial = preview.Initial
	active.Actions = preview.Actions
	active.ObservedAt = preview.ObservedAt
	active.Next = 0
	active.Pending = false
	active.NeedsConfirmation = false
	active.Accepted = true
	return ps.SaveDDNSPlan(ctx, *active)
}
