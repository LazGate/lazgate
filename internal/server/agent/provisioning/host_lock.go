package provisioning

import "context"

type hostLockBypassKey struct{}

// Detached launcher/observer scripts take only their control lock. Their root
// job acquires the common execution lock independently of the SSH connection.
func withoutHostLock(ctx context.Context) context.Context {
	return context.WithValue(ctx, hostLockBypassKey{}, true)
}

// DetachedControlContext is reserved for launch/observe/control scripts whose
// independent root worker takes the host execution lock itself.
func DetachedControlContext(ctx context.Context) context.Context { return withoutHostLock(ctx) }
