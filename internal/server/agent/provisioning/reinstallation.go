package provisioning

import (
	"context"
	"laz/internal/common/util"
)

type reinstallationKey struct{}
type ReinstallationOwner struct {
	OperationID   util.UUID `json:"operation_id"`
	ReplacementID util.UUID `json:"replacement_id"`
}
type Reinstallation struct {
	Previous, Next, PriorOperation, PriorReplacement util.UUID
	Ancestors                                        []ReinstallationOwner
}

func WithReinstallation(ctx context.Context, previous, next util.UUID) context.Context {
	return context.WithValue(ctx, reinstallationKey{}, Reinstallation{Previous: previous, Next: next})
}
func ReinstallationFromContext(ctx context.Context) Reinstallation {
	v, _ := ctx.Value(reinstallationKey{}).(Reinstallation)
	return v
}

type bootstrapAccessKey struct{}

func WithBootstrapAccess(ctx context.Context, access SSHConfig) context.Context {
	return context.WithValue(ctx, bootstrapAccessKey{}, access)
}
func BootstrapAccess(ctx context.Context, fallback SSHConfig) SSHConfig {
	if access, ok := ctx.Value(bootstrapAccessKey{}).(SSHConfig); ok {
		return access
	}
	return fallback
}

func WithReinstallationRestart(ctx context.Context, operation, replacement util.UUID, ancestors ...ReinstallationOwner) context.Context {
	value := ReinstallationFromContext(ctx)
	value.PriorOperation, value.PriorReplacement = operation, replacement
	value.Ancestors = ancestors
	return context.WithValue(ctx, reinstallationKey{}, value)
}

func (r Reinstallation) PreviousInstallations() []util.UUID {
	ids := []util.UUID{r.PriorReplacement}
	for _, owner := range r.Ancestors {
		ids = append(ids, owner.ReplacementID)
	}
	return ids
}

type installationCleanupKey struct{}

func WithInstallationCleanup(ctx context.Context, lineage []ReinstallationOwner) context.Context {
	return context.WithValue(ctx, installationCleanupKey{}, lineage)
}
