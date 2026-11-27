package model

import (
	"time"

	"laz/internal/common/util"
)

type ConfigKind string

const (
	ConfigHy2URI      ConfigKind = "hy2_uri"
	ConfigAmneziaVPN  ConfigKind = "amnezia_vpn"
	ConfigAmneziaConf ConfigKind = "amnezia_conf"
	ConfigSingBoxJSON ConfigKind = "singbox_json"
	ConfigMasqueJSON  ConfigKind = "masque_json"
	ConfigAppleRelay  ConfigKind = "apple_relay"
)

type IssuedConfig struct {
	ID           util.UUID
	ConnectionID util.UUID
	Kind         ConfigKind
	Slug         string
	Name         string
	Client       string
	ContentType  string
	Config       string
	Status       Status
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

type ConfigProfile struct {
	ID             util.UUID
	Protocol       Protocol
	Kind           ConfigKind
	Slug           string
	Name           string
	Client         string
	ContentType    string
	ConfigTemplate string
	Status         Status
	CreatedAt      time.Time
	UpdatedAt      time.Time
}
