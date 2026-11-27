package model

import (
	"time"

	"laz/internal/common/util"
)

type MasqueConnectionMaterial struct {
	ConnectionID   util.UUID
	Password       string
	PasswordHash   string
	PublicKeySPKI  []byte
	CertificatePEM string
	PrivateKeyPEM  string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type MasqueNodeConfig struct {
	NodeID          util.UUID
	EndpointHost    string
	SettingsJSON    string
	OutgoingIPv6    bool
	ClientCAPEM     string
	ClientCAKeyPEM  string
	ConfigVersionMS int64
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

type MasqueConfigSource struct {
	Name     string
	Material MasqueConnectionMaterial
}
