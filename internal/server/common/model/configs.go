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
	ConfigMihomoYAML  ConfigKind = "mihomo_yaml"
	ConfigSingBoxJSON ConfigKind = "singbox_json"
	ConfigXrayJSON    ConfigKind = "xray_json"
	ConfigMasqueJSON  ConfigKind = "masque_json"
	ConfigAppleRelay  ConfigKind = "apple_relay"
)

// ConfigExport is a transient adapter result and the legacy migration record.
// It is never persisted by new exports.
type ConfigExport struct {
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
