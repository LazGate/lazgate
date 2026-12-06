package operations

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
)

// BootstrapJob is sealed in the existing outbox before the first remote mutation.
// Seed contains permanent identities, credentials and the accepted server plan.
type BootstrapJob struct {
	Snapshot    *provisioning.ServerSnapshot `json:"snapshot,omitempty"`
	OperationID util.UUID                    `json:"operation_id"`
	Seed        json.RawMessage              `json:"seed"`
	Access      provisioning.SSHConfig       `json:"access"`
	Upgrade     bool                         `json:"upgrade"`
	Plan        *provisioning.PackagePlan    `json:"plan,omitempty"`
}

type BootstrapQueue interface {
	QueueBootstrap(context.Context, util.UUID, util.UUID, queue.Message) error
}

type BootstrapHandlerFunc func(context.Context, queue.Message) (Result, error)

func (f BootstrapHandlerFunc) Handle(ctx context.Context, m queue.Message) (Result, error) {
	return f(ctx, m)
}

func EnqueueBootstrap(ctx context.Context, journal OperationJournal, op Operation, nodeID util.UUID, protocol string, seed any, access provisioning.SSHConfig, upgrade bool) error {
	st, ok := journal.(BootstrapQueue)
	if !ok {
		return errors.New("persistent bootstrap queue is unavailable")
	}
	raw, err := json.Marshal(seed)
	if err != nil {
		return err
	}
	access.Trust = nil
	job := BootstrapJob{Snapshot: provisioning.AcceptedSnapshot(ctx), OperationID: op.ID, Seed: raw, Access: access, Upgrade: upgrade, Plan: provisioning.AcceptedPackagePlan(ctx)}
	payload, err := json.Marshal(job)
	if err != nil {
		return err
	}
	m := queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: protocol + ".install.bootstrap", Payload: payload, Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}
	return st.QueueBootstrap(ctx, op.ID, nodeID, m)
}

func ReadBootstrap(ctx context.Context, m queue.Message, seed any) (context.Context, BootstrapJob, error) {
	var job BootstrapJob
	if err := json.Unmarshal(m.Payload, &job); err != nil {
		return ctx, job, err
	}
	if job.OperationID.IsZero() {
		return ctx, job, errors.New("missing bootstrap operation identity")
	}
	if err := json.Unmarshal(job.Seed, seed); err != nil {
		return ctx, job, err
	}
	if job.Snapshot != nil {
		ctx = provisioning.WithServerSnapshot(ctx, *job.Snapshot)
	}
	if job.Plan != nil {
		ctx = provisioning.WithAcceptedPackagePlan(ctx, *job.Plan)
	}
	return ctx, job, nil
}

func CertificateWait(err error) (Result, bool) {
	if errors.Is(err, provisioning.ErrCertificatePending) {
		return Result{Status: queue.StatusPending, RetryAt: time.Now().Add(15 * time.Second), PublicReason: err.Error()}, true
	}
	var problem *provisioning.ACMEProblem
	if errors.As(err, &problem) && !problem.RetryAt.IsZero() && problem.RetryAt.After(time.Now()) {
		return Result{Status: queue.StatusPending, RetryAt: problem.RetryAt, PublicReason: problem.Error()}, true
	}
	return Result{}, false
}

func ReinstallationBootstrap(id util.UUID, protocol string, seed any, access provisioning.SSHConfig) (queue.Message, error) {
	raw, err := json.Marshal(seed)
	if err != nil {
		return queue.Message{}, err
	}
	access.Trust = nil
	payload, err := json.Marshal(BootstrapJob{OperationID: id, Seed: raw, Access: access})
	if err != nil {
		return queue.Message{}, err
	}
	return queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: protocol + ".install.bootstrap", Payload: payload, Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}, nil
}
