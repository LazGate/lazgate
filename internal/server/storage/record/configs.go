package record

import (
	"time"

	"laz/internal/common/util"
)

type IssuedConfig struct {
	ID           util.UUID
	ConnectionID util.UUID
	Kind         string
	Slug         string
	Name         string
	Client       string
	ContentType  string
	Config       string
	Status       string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

type ConfigProfile struct {
	ID             util.UUID
	Protocol       string
	Kind           string
	Slug           string
	Name           string
	Client         string
	ContentType    string
	ConfigTemplate string
	Status         string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}
