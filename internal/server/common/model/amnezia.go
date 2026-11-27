package model

import (
	"time"

	"laz/internal/common/util"
)

type AmneziaWGNodeConfig struct {
	OutgoingIPv6           bool
	ProtectInternal        bool
	BlockedCountriesJSON   string
	NodeID                 util.UUID
	EndpointHost           string
	EndpointPort           int
	ListenPort             int
	ServerIPv4             string
	ClientIPv4CIDR         string
	FirstClientIPv4        string
	LastClientIPv4         string
	DNS                    string
	MTU                    int
	PersistentKeepalive    int
	ClientRouteAllowedIPs  string
	ClientRouteMode        string
	ClientExcludedRoutes   string
	ServerPrivateKey       string
	HeaderProtectionKey    string
	ContentPaddingAddition string
	TimingsJSON            string
	RandomTrailers         bool
	DisableCookies         bool
	AppliedConfigVersionMS int64
	ConfigErrorID          util.UUID
	ServerPublicKey        string
	JC                     int
	JMin                   int
	JMax                   int
	S1                     int
	S2                     int
	H1                     string
	H2                     string
	H3                     string
	H4                     string
	S3                     int
	S4                     int
	I1                     string
	I2                     string
	I3                     string
	I4                     string
	I5                     string
	ConfigVersionMS        int64
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

type AmneziaWGConnectionMaterial struct {
	ConnectionID     util.UUID
	NodeID           util.UUID
	ClientPublicKey  string
	ClientPrivateKey string
	PresharedKey     string
	AssignedIPv4     string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

type AmneziaWGSyncMaterial struct {
	ConnectionID        util.UUID
	NodeID              util.UUID
	DesiredStatus       ConnectionStatus
	ClientPublicKey     string
	PresharedKey        string
	AssignedIPv4        string
	PersistentKeepalive int
	OutgoingIPv6        bool
}
