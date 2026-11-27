package store

import (
	"time"

	"laz/internal/common/util"
)

type scanner interface {
	Scan(dest ...any) error
}

func NewID(_ string) util.UUID {
	return util.New()
}

func now() time.Time {
	return time.Now().UTC()
}
