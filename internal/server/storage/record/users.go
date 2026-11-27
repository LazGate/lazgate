package record

import (
	"time"

	"laz/internal/common/util"
)

type User struct {
	System      bool
	ID          util.UUID
	Username    string
	DisplayName string
	Status      string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}
