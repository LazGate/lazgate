package common

import (
	"context"
	"errors"
	"fmt"
	commonproto "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/util"
	"strconv"

	agentstore "laz/internal/agent/store"
	"laz/internal/common/protocol"

	"google.golang.org/protobuf/proto"
)

type ManifestChange interface {
	GetConnectionId() *commonproto.UUID
	GetOp() commonproto.CredentialChangeOp
}
type ManifestResponse[T ManifestChange] interface {
	proto.Message
	GetChanges() []T
	GetManifestStartedAt() int64
	GetFull() bool
	GetError() string
}
type ManifestSource[T ManifestChange, R ManifestResponse[T]] struct {
	Fetch func(context.Context, protocol.Request) (R, error)
}

func (s ManifestSource[T, R]) FetchSyncPage(ctx context.Context, req protocol.Request) (protocol.Response[T], error) {
	manifest, err := s.Fetch(ctx, req)
	if err != nil {
		return protocol.Response[T]{}, err
	}
	if err := protocol.ValidateUUIDs(manifest); err != nil {
		return protocol.Response[T]{}, err
	}
	if manifest.GetError() != "" {
		return protocol.Response[T]{}, fmt.Errorf("auth manifest rejected: %s", manifest.GetError())
	}
	changes := make([]protocol.Change[T], 0, len(manifest.GetChanges()))
	for _, c := range manifest.GetChanges() {
		op := protocol.OperationDelete
		if c.GetOp() == commonproto.CredentialChangeOp_CREDENTIAL_CHANGE_OP_UPSERT {
			op = protocol.OperationUpsert
		}
		changes = append(changes, protocol.Change[T]{ConnectionID: protocol.UUIDValue(c.GetConnectionId()), Operation: op, Payload: c})
	}
	protocol.SortChanges(changes)
	return protocol.Response[T]{ManifestStartedAtMS: manifest.GetManifestStartedAt(), Full: manifest.GetFull(), Changes: changes}, nil
}

type AuthStore interface {
	GetState(context.Context, string) (string, error)
	SetState(context.Context, string, string) error
	ListAuthUserIDs(context.Context) ([]util.UUID, error)
	GetAuthUserByConnectionID(context.Context, util.UUID) (agentstore.AuthUser, error)
	GetAuthIdentities(context.Context, []util.UUID) ([]agentstore.AuthIdentity, error)
	UpsertAuthUser(context.Context, agentstore.AuthUser) error
	DeleteAuthUsers(context.Context, []util.UUID) error
}

type CredentialRuntime[T any] interface {
	ApplyCredential(context.Context, T) (agentstore.AuthUser, error)
	RemoveCredential(context.Context, agentstore.AuthUser) error
}

type CredentialReconciler interface {
	ReconcileCredentials(context.Context, map[util.UUID]string) error
}

const AuthSyncCursorKey = "last_applied_auth_manifest_started_at"

type CredentialSync[T any] struct {
	Store   AuthStore
	Source  Source[T]
	Runtime CredentialRuntime[T]
}

func (s CredentialSync[T]) RunOnce(ctx context.Context, full bool) error {
	return (Engine[T]{CursorKey: AuthSyncCursorKey, Cursors: authCursor{s.Store}, Source: s.Source, Applier: s}).Run(ctx, full)
}

func (s CredentialSync[T]) Sync(ctx context.Context, full bool) (int64, error) {
	return (Engine[T]{CursorKey: AuthSyncCursorKey, Cursors: authCursor{s.Store}, Source: s.Source, Applier: s}).RunWithCursor(ctx, full)
}

type authCursor struct{ store AuthStore }

func (s authCursor) LoadSyncCursor(ctx context.Context, key string) (int64, bool, error) {
	raw, err := s.store.GetState(ctx, key)
	if errors.Is(err, agentstore.ErrNotFound) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	return v, true, err
}
func (s authCursor) SaveSyncCursor(ctx context.Context, key string, v int64) error {
	return s.store.SetState(ctx, key, strconv.FormatInt(v, 10))
}

func (s CredentialSync[T]) BeginSyncPass(ctx context.Context, full bool) (Pass[T], error) {
	p := &credentialSyncPass[T]{sync: s, full: full}
	if full {
		ids, err := s.Store.ListAuthUserIDs(ctx)
		if err != nil {
			return nil, err
		}
		p.remaining = make(map[util.UUID]struct{}, len(ids))
		for _, id := range ids {
			p.remaining[id] = struct{}{}
		}
		if _, ok := s.Runtime.(CredentialReconciler); ok {
			p.keep = map[util.UUID]string{}
		}
	}
	return p, nil
}

type credentialSyncPass[T any] struct {
	sync      CredentialSync[T]
	full      bool
	remaining map[util.UUID]struct{}
	keep      map[util.UUID]string
}

func (p *credentialSyncPass[T]) ApplySyncChange(ctx context.Context, c protocol.Change[T]) error {
	if c.Operation == protocol.OperationUpsert {
		u, err := p.sync.Runtime.ApplyCredential(ctx, c.Payload)
		if err != nil {
			return err
		}
		if lifecycle, ok := p.sync.Runtime.(CredentialChangeLifecycle); ok {
			old, err := p.sync.Store.GetAuthUserByConnectionID(ctx, c.ConnectionID)
			if err != nil && !errors.Is(err, agentstore.ErrNotFound) {
				return err
			}
			if err := lifecycle.PrepareCredentialChange(ctx, old, &u); err != nil {
				return err
			}
		}
		if err := p.sync.Store.UpsertAuthUser(ctx, u); err != nil {
			return err
		}
		delete(p.remaining, c.ConnectionID)
		if p.keep != nil {
			p.keep[c.ConnectionID] = u.NativeAuthID
		}
		return nil
	}
	if err := p.remove(ctx, []util.UUID{c.ConnectionID}); err != nil {
		return err
	}
	delete(p.remaining, c.ConnectionID)
	delete(p.keep, c.ConnectionID)
	return nil
}

func (p *credentialSyncPass[T]) remove(ctx context.Context, ids []util.UUID) error {
	users, err := p.sync.Store.GetAuthIdentities(ctx, ids)
	if err != nil {
		return err
	}
	for _, identity := range users {
		u := agentstore.AuthUser{ConnectionID: identity.ConnectionID, NativeAuthID: identity.NativeAuthID}
		if lifecycle, ok := p.sync.Runtime.(CredentialChangeLifecycle); ok {
			if err := lifecycle.PrepareCredentialChange(ctx, u, nil); err != nil {
				return err
			}
		}
		// Native peers must be removed before losing their local identity.
		// Authorization-based protocols persist revocations in the lifecycle.
		if err := p.sync.Runtime.RemoveCredential(ctx, u); err != nil {
			return err
		}
	}
	return p.sync.Store.DeleteAuthUsers(ctx, ids)
}
func (p *credentialSyncPass[T]) FinishSyncPass(ctx context.Context, _ PassResult) error {
	if p.full {
		ids := make([]util.UUID, 0, agentstore.AuthIdentityBatchSize)
		for id := range p.remaining {
			ids = append(ids, id)
			if len(ids) == cap(ids) {
				if err := p.remove(ctx, ids); err != nil {
					return err
				}
				ids = ids[:0]
			}
		}
		if len(ids) > 0 {
			if err := p.remove(ctx, ids); err != nil {
				return err
			}
		}
		if reconciler, ok := p.sync.Runtime.(CredentialReconciler); ok {
			if err := reconciler.ReconcileCredentials(ctx, p.keep); err != nil {
				return err
			}
		}
	}
	if lifecycle, ok := p.sync.Runtime.(CredentialChangeLifecycle); ok {
		return lifecycle.FinishCredentialChanges(ctx)
	}
	return nil
}
