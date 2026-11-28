package model

import (
	"laz/internal/common/util"
	"time"
)

// ProfileGroup organizes independent client profiles. It is not read at export time.
type ProfileGroup struct {
	ID        util.UUID
	Slug      string
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ClientProfile is self-contained. Config contains universal rules for this client.
// Slug and Name are copied from the group; there is no runtime inheritance.
type ClientProfile struct {
	ID          util.UUID
	GroupID     util.UUID
	Client      string
	Slug        string
	Name        string
	Description string
	Status      Status
	Config      RoutingConfig
	CreatedAt   time.Time
	UpdatedAt   time.Time
}
