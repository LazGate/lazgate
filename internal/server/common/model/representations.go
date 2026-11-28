package model

// AppleRepresentationData contains stable packaging metadata, not a profile or
// a second identity. Password is encrypted by SecureStore.
type AppleRepresentationData struct {
	ProfileUUID  string `json:"profile_uuid"`
	RelayUUID    string `json:"relay_uuid"`
	IdentityUUID string `json:"identity_uuid"`
	Password     string `json:"password"`
}

// RepresentationSettings is a projection for catalog discovery. It excludes
// connection credentials, CA keys and server private keys.
type RepresentationSettings struct {
	Amnezia        AmneziaRepresentationSettings
	Protocol       Protocol
	ObfsEnabled    bool
	ObfsType       string
	MasqueSettings string
}

// Non-secret settings needed to decide client compatibility.
type AmneziaRepresentationSettings struct {
	ContentPaddingAddition string
	TimingsJSON            string
	DNS                    string
	AllowedIPs             string
	OutgoingIPv6           bool
	PersistentKeepalive    int
}
