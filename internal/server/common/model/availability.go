package model

import (
	"time"

	"laz/internal/common/util"
)

const NodeHeartbeatFreshness = 60 * time.Second

type NodeRuntime struct {
	CertificateExpiresAt        *int64
	CertificateCollectionFailed bool
	CollectionIntervalSeconds   int
	HeartbeatIntervalSeconds    int
	AgentInstallationID         util.UUID
	NodeInstanceID              util.UUID
	AgentStatus                 string
	LastHeartbeatAt             time.Time
	AgentVersion                string
	ProtocolVersion             string
	ServiceStatus               string
	RecentMessage               string
	UpdatedAt                   time.Time
}

type NodeStatusInterval struct {
	VPNObserved         bool
	ID                  util.UUID
	AgentInstallationID util.UUID
	NodeInstanceID      util.UUID
	Status              string
	StartedAtMS         int64
	EndedAtMS           int64
}

type NodeOnlineConnection struct {
	NodeInstanceID util.UUID
	ConnectionID   util.UUID
	NativeAuthID   string
	Count          int
	FirstSeenAt    time.Time
	LastSeenAt     time.Time
}

// CertificateStatus is only used for a managed Shoes listener. Missing
// material during initial issuance has no timestamp.
func (r NodeRuntime) CertificateStatus(now time.Time) string {
	if r.CertificateCollectionFailed {
		return "unavailable"
	}
	if r.CertificateExpiresAt == nil {
		return "pending"
	}
	if *r.CertificateExpiresAt <= now.Unix() {
		return "error"
	}
	if *r.CertificateExpiresAt <= now.Add(72*time.Hour).Unix() {
		return "warning"
	}
	return "ok"
}
