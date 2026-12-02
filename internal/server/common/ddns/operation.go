package ddns

import (
	"context"
	"laz/internal/common/util"
)

type operationKey struct{}

func WithOperation(ctx context.Context, id util.UUID) context.Context {
	return context.WithValue(ctx, operationKey{}, id)
}
func operationID(ctx context.Context) util.UUID {
	id, _ := ctx.Value(operationKey{}).(util.UUID)
	return id
}
