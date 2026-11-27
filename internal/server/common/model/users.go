package model

import (
	"time"

	"laz/internal/common/util"
)

type UserStatus string

const (
	UserStatusActive  UserStatus = "active"
	UserStatusHeld    UserStatus = "held"
	UserStatusDeleted UserStatus = "deleted"
)

type User struct {
	System      bool
	ID          util.UUID
	Username    string
	DisplayName string
	Status      UserStatus
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type UserSummary struct {
	User        User
	Connections []ConnectionSummary
	Configs     []IssuedConfig
	Profiles    []ConfigProfile
	Generated   time.Time
}
