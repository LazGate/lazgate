// Package actor carries the initiator of audited and queued work.
package actor

import (
	"context"

	"laz/internal/common/util"
)

type Actor struct {
	Name       string
	IdentityID util.UUID
}
type contextKey struct{}

func WithContext(ctx context.Context, actor Actor) context.Context {
	return context.WithValue(ctx, contextKey{}, actor)
}
func FromContext(ctx context.Context) (Actor, bool) {
	actor, ok := ctx.Value(contextKey{}).(Actor)
	return actor, ok
}
