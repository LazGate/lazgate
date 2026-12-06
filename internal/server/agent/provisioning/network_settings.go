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

// RefreshInstallationDDNS keeps the user's selection separate from addresses
// already resolved by this installation. Plan/adoption evidence belongs to the
// operation and is deliberately absent from persisted network preferences.
func RefreshInstallationDDNS(resolved, selection **ddns.Installation, current *ddns.Installation) {
	previous := *selection
	if previous != nil && current != nil && previous.EntryID == current.EntryID &&
		previous.Subdomain == current.Subdomain && previous.IPMode == current.IPMode &&
		previous.IPv4 == current.IPv4 && previous.IPv6 == current.IPv6 && *resolved != nil {
		return
	}
	clone := func(value *ddns.Installation) *ddns.Installation {
		if value == nil {
			return nil
		}
		copy := *value
		copy.ExpectedRecords = append([]ddns.Record(nil), value.ExpectedRecords...)
		return &copy
	}
	*resolved, *selection = clone(current), clone(current)
}
