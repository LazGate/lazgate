package hostfirewall

import "context"

type RunCommand = func(context.Context, string) (string, error)
type ActionNameKey struct{}
type ObservationOnlyKey struct{}

func ObservationContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, ObservationOnlyKey{}, true)
}
func withActionName(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, ActionNameKey{}, name)
}
