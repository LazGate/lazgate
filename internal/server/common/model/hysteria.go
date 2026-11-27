package model

import (
	"time"

	digest "laz/internal/common/digest"
	"laz/internal/common/util"
)

type Hysteria2NodeConfig struct {
	MasqueradeFileSetID    digest.SHA256
	SettingsJSON           string
	AppliedConfigVersionMS int64
	ConfigErrorID          util.UUID
	NodeID                 util.UUID
	EndpointHost           string
	EndpointPort           int
	ObfsEnabled            bool
	ObfsType               string
	ObfsPassword           string
	UseIPv6                bool
	MasqueradeURL          string
	ConfigVersionMS        int64
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

type HysteriaFileSet struct {
	ID           digest.SHA256
	Archive      string
	ManifestJSON string
}

type Hysteria2ConfigSource struct {
	ConnectionID util.UUID
	Name         string
	Password     string
}

type Hysteria2ConnectionMaterial struct {
	ConnectionID util.UUID
	Password     string
	PasswordHash string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}
