package model

import (
	"time"

	"laz/internal/common/util"
)

type ConnectionStatus string

const (
	ConnectionStatusActive  ConnectionStatus = "active"
	ConnectionStatusAbsent  ConnectionStatus = "absent"
	ConnectionStatusHeld    ConnectionStatus = "held"
	ConnectionStatusDeleted ConnectionStatus = "deleted"
	ConnectionStatusError   ConnectionStatus = "error"
)

type Protocol string

const (
	ProtocolHysteria2 Protocol = "hysteria2"
	ProtocolMasque    Protocol = "masque"
	ProtocolAmneziaWG Protocol = "amneziawg"
)

type Connection struct {
	ID               util.UUID
	UserID           util.UUID
	NodeID           util.UUID
	Name             string
	Protocol         Protocol
	DesiredStatus    ConnectionStatus
	AppliedStatus    ConnectionStatus
	DesiredVersionMS int64
	AppliedVersionMS int64
	LastErrorID      util.UUID
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

type ConnectionGroup struct {
	ID            util.UUID   `json:"id"`
	UserID        util.UUID   `json:"-"`
	Name          string      `json:"name"`
	ConnectionIDs []util.UUID `json:"connection_ids"`
}

type ConnectionBundle struct {
	GroupID                     util.UUID
	ExpectedNodeConfigVersionMS int64
	Connection                  Connection
	Hysteria2Material           *Hysteria2ConnectionMaterial
	MasqueMaterial              *MasqueConnectionMaterial
	AmneziaWGMaterial           *AmneziaWGConnectionMaterial
}

func (c Connection) Pending() bool {
	return c.DesiredStatus != c.AppliedStatus || c.DesiredVersionMS > c.AppliedVersionMS
}

type ConnectionSummary struct {
	Connection Connection
	Node       Node
}
