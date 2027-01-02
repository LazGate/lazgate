package common

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	agentstore "laz/internal/agent/store"
	"laz/internal/common/util"
)

// CredentialChangeLifecycle persists cleanup intent before local credentials
// change and completes cleanup afterwards. Finish also runs on empty sync passes.
type CredentialChangeLifecycle interface {
	PrepareCredentialChange(context.Context, agentstore.AuthUser, *agentstore.AuthUser) error
	FinishCredentialChanges(context.Context) error
}

type CredentialRevocations struct {
	Store interface {
		GetState(context.Context, string) (string, error)
		SetState(context.Context, string, string) error
	}
	Kick      func(context.Context, util.UUID) error
	KickBatch func(context.Context, []util.UUID) error
}

// NativeCredentialRevocations retains the protocol identity until the kick is
// acknowledged, even if the local credential was already deleted.
type NativeCredentialRevocations struct {
	Store interface {
		GetState(context.Context, string) (string, error)
		SetState(context.Context, string, string) error
	}
	Kick func(context.Context, string) error
}

func (r *NativeCredentialRevocations) queue() revocationQueue[string] {
	return revocationQueue[string]{r.Store, "pending_native_credential_revocations", r.Kick}
}
func (r *NativeCredentialRevocations) PrepareCredentialChange(ctx context.Context, old agentstore.AuthUser, next *agentstore.AuthUser) error {
	if old.NativeAuthID == "" || (next != nil && old.NativeAuthID == next.NativeAuthID && bytes.Equal(old.NativeMeta, next.NativeMeta)) {
		return nil
	}
	return r.queue().add(ctx, old.NativeAuthID)
}
func (r *NativeCredentialRevocations) FinishCredentialChanges(ctx context.Context) error {
	return r.queue().finish(ctx)
}

type revocationQueue[T comparable] struct {
	store interface {
		GetState(context.Context, string) (string, error)
		SetState(context.Context, string, string) error
	}
	key  string
	kick func(context.Context, T) error
}

func (q revocationQueue[T]) pending(ctx context.Context) ([]T, error) {
	raw, err := q.store.GetState(ctx, q.key)
	if errors.Is(err, agentstore.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []T
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, err
	}
	var zero T
	for _, id := range ids {
		if id == zero {
			return nil, errors.New("invalid pending revocation identity")
		}
	}
	return ids, nil
}
func (q revocationQueue[T]) save(ctx context.Context, ids []T) error {
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	return q.store.SetState(ctx, q.key, string(raw))
}
func (q revocationQueue[T]) add(ctx context.Context, id T) error {
	ids, err := q.pending(ctx)
	if err != nil {
		return err
	}
	for _, pending := range ids {
		if pending == id {
			return nil
		}
	}
	return q.save(ctx, append(ids, id))
}
func (q revocationQueue[T]) finish(ctx context.Context) error {
	ids, err := q.pending(ctx)
	if err != nil {
		return err
	}
	for len(ids) > 0 {
		if err := q.kick(ctx, ids[0]); err != nil {
			return err
		}
		ids = ids[1:]
		if err := q.save(ctx, ids); err != nil {
			return err
		}
	}
	return nil
}

const pendingRevocationsKey = "pending_credential_revocations"

func (r *CredentialRevocations) queue() revocationQueue[util.UUID] {
	return revocationQueue[util.UUID]{r.Store, pendingRevocationsKey, r.Kick}
}
func (r *CredentialRevocations) PrepareCredentialChange(ctx context.Context, old agentstore.AuthUser, next *agentstore.AuthUser) error {
	if old.ConnectionID.IsZero() {
		return nil
	}
	if next != nil && old.NativeAuthID == next.NativeAuthID && bytes.Equal(old.NativeMeta, next.NativeMeta) {
		return nil
	}
	return r.queue().add(ctx, old.ConnectionID)
}
func (r *CredentialRevocations) FinishCredentialChanges(ctx context.Context) error {
	if r.KickBatch != nil {
		q := r.queue()
		ids, err := q.pending(ctx)
		if err != nil || len(ids) == 0 {
			return err
		}
		if err = r.KickBatch(ctx, ids); err != nil {
			return err
		}
		return q.save(ctx, nil)
	}
	return r.queue().finish(ctx)
}
