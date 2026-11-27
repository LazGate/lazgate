package common

import (
	"context"
	"laz/internal/common/util"
)

// UUIDAuthLookup is for native APIs whose accounting IDs already are connection
// UUIDs. The receiving server still validates ownership against the sender node.
type UUIDAuthLookup struct{}

func (UUIDAuthLookup) GetConnectionIDByNativeAuthID(_ context.Context, id string) (util.UUID, error) {
	return util.Parse(id)
}
