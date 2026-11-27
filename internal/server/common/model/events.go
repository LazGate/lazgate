package model

import (
	"laz/internal/common/util"
)

type EventStatus string

const (
	EventPending   EventStatus = "pending"
	EventDelivered EventStatus = "delivered"
	EventExpired   EventStatus = "expired"
)

type Event struct {
	ID            util.UUID
	Topic         string
	Status        EventStatus
	Type          string
	EntityType    string
	EntityID      util.UUID
	Actor         string
	Message       string
	PayloadJSON   string
	CreatedAtMS   int64
	DeliveredAtMS int64
	ExpiresAtMS   int64
}
