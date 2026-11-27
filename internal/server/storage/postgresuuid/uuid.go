// Package postgresuuid adapts internal UUIDs to PostgreSQL's native UUID type.
package postgresuuid

import (
	"github.com/jackc/pgx/v5/pgtype"
	"laz/internal/common/util"
)

func Value(id util.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: [16]byte(id), Valid: !id.IsZero()}
}
