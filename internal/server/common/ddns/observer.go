package ddns

import "context"

// Observer sees request metadata and HTTP status only, never headers or bodies.
type Observer func(context.Context, string, string, string) (func(int, error) error, error)
type observerKey struct{}

func WithObserver(ctx context.Context, observer Observer) context.Context {
	return context.WithValue(ctx, observerKey{}, observer)
}
