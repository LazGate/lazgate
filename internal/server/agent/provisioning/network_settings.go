package provisioning

import (
	"context"
	"laz/internal/common/util"
	"laz/internal/server/common/ddns"
)

type NetworkSettings struct {
	OutgoingIPv6 OutgoingIPv6Mode   `json:"outgoing_ipv6"`
	DDNS         *ddns.Installation `json:"ddns"`
}

type AddressChange struct {
	IPMode   string             `json:"ip_mode"`
	IPv4     string             `json:"ipv4"`
	IPv6     string             `json:"ipv6"`
	Endpoint string             `json:"endpoint"`
	Resolved *ddns.Installation `json:"resolved,omitempty"`
}
type NetworkSettingsStore interface {
	GetNodeNetworkSettings(context.Context, util.UUID) (*NetworkSettings, error)
	SaveNodeNetworkSettings(context.Context, util.UUID, *NetworkSettings) error
}

func SaveNetworkPreferences(ctx context.Context, source any, node util.UUID, mode OutgoingIPv6Mode, binding *ddns.Installation) error {
	if st, ok := source.(NetworkSettingsStore); ok {
		if mode == "" {
			mode = IPv6Auto
		}
		return st.SaveNodeNetworkSettings(ctx, node, &NetworkSettings{OutgoingIPv6: mode, DDNS: binding})
	}
	return nil
}
