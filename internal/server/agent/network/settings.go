package network

import (
	"context"
	"errors"
	"time"

	"laz/internal/common/networkprobe"
	"laz/internal/common/util"
	agentcommon "laz/internal/server/agent/common"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
)

// Existing records can remain cached for an hour (for example deSEC's TTL).
const dnsPropagationTimeout = 2 * time.Hour

type Settings struct {
	ConfigureNetwork func(*operations.SettingsUpdate, bool) (string, error)
	DNS              *ddns.Service
	Inspect          func(context.Context, util.UUID, model.NodeType, bool) (networkprobe.Result, error)
}

func Bind(h *operations.SettingsUpdateHandler, dns *ddns.Service, requesters map[model.NodeType]agentcommon.RuntimeRequester) {
	s := Settings{ConfigureNetwork: h.ConfigureNetwork, DNS: dns, Inspect: func(ctx context.Context, id util.UUID, kind model.NodeType, checkIPv6 bool) (networkprobe.Result, error) {
		requester := requesters[kind]
		if requester == nil {
			return networkprobe.Result{}, agentcommon.ErrNetworkInspection
		}
		return agentcommon.InspectNetwork(ctx, requester, id, checkIPv6)
	}}
	h.Prepare = s.Prepare
	h.DNS = s.ApplyDNS
	h.WaitDNS = s.WaitDNS
	h.Cleanup = s.Cleanup
}

func (s Settings) Prepare(ctx context.Context, p *operations.SettingsUpdate) (string, error) {
	if p.Network == nil {
		return "", nil
	}
	if err := p.Network.OutgoingIPv6.Validate(); err != nil {
		return "Некорректный режим исходящего IPv6", nil
	}
	var resolved *ddns.Installation
	if p.Network.DDNS != nil {
		v := *p.Network.DDNS
		resolved = &v
		if err := resolved.Validate(); err != nil {
			return err.Error(), nil
		}
	}
	mode := p.Network.OutgoingIPv6
	enabled := mode == provisioning.IPv6On
	addresses := resolved
	if p.AddressChange != nil {
		addresses = &ddns.Installation{IPMode: p.AddressChange.IPMode, IPv4: p.AddressChange.IPv4, IPv6: p.AddressChange.IPv6}
		if err := addresses.ValidateAddresses(); err != nil {
			return err.Error(), nil
		}
	}
	if mode == "" || mode == provisioning.IPv6Auto || addresses != nil && (addresses.IPv4 == "auto" || addresses.IPv6 == "auto") {
		kind := model.NodeTypeNativeHy2
		if p.Shoes != nil {
			kind = model.NodeTypeNativeShoes
		}
		if p.Amnezia != nil {
			kind = model.NodeTypeNativeAmneziaWG
		}
		if p.Masque != nil {
			kind = model.NodeTypeNativeMasque
		}
		snapshot, err := s.Inspect(ctx, p.NodeID, kind, mode == "" || mode == provisioning.IPv6Auto)
		if err != nil {
			if errors.Is(err, agentcommon.ErrNetworkInspection) {
				return err.Error(), nil
			}
			return "", err
		}
		if mode == "" || mode == provisioning.IPv6Auto {
			enabled = snapshot.OutgoingIPv6
		}
		if addresses != nil {
			if err = provisioning.ResolveDDNSInventory(addresses, snapshot.Inventory); err != nil {
				return err.Error(), nil
			}
		}
	}
	if p.AddressChange != nil {
		p.AddressChange.Resolved = addresses
		if resolved != nil {
			resolved.IPv4, resolved.IPv6 = addresses.IPv4, addresses.IPv6
		} else {
			endpoint := addressEndpoint(p.AddressChange, addresses)
			if p.Shoes != nil {
				p.Shoes.EndpointHost = endpoint
			}
			if p.Amnezia != nil {
				p.Amnezia.EndpointHost = endpoint
			}
			if p.Hysteria != nil {
				p.Hysteria.EndpointHost = endpoint
			}
		}
	}
	if reason, err := s.ConfigureNetwork(p, enabled); reason != "" || err != nil {
		return reason, err
	}
	p.ResolvedOutgoingIPv6 = &enabled
	p.ResolvedDDNS = resolved
	p.DNSDeadlineMS = time.Now().Add(dnsPropagationTimeout).UnixMilli()
	return "", nil
}
func sameName(a, b *ddns.Installation) bool {
	return a != nil && b != nil && a.EntryID == b.EntryID && a.Subdomain == b.Subdomain
}
func (s Settings) ApplyDNS(ctx context.Context, p operations.SettingsUpdate, rollback bool) error {
	if !rollback {
		return s.DNS.Reconcile(ctx, p.NodeID, p.ResolvedDDNS, p.PreviousDDNS)
	}
	if err := s.DNS.Reconcile(ctx, p.NodeID, p.PreviousDDNS, p.ResolvedDDNS); err != nil {
		return err
	}
	if !sameName(p.ResolvedDDNS, p.PreviousDDNS) {
		return s.DNS.Remove(ctx, p.NodeID, p.ResolvedDDNS)
	}
	return nil
}
func (s Settings) WaitDNS(ctx context.Context, p operations.SettingsUpdate) error {
	if p.ResolvedDDNS == nil {
		return waitAddressDNS(ctx, p)
	}
	name, err := s.DNS.InstallationName(ctx, p.ResolvedDDNS)
	if err != nil {
		return err
	}
	return ddns.WaitDNS(ctx, name, p.ResolvedDDNS)
}
func (s Settings) Cleanup(ctx context.Context, p operations.SettingsUpdate) error {
	if !sameName(p.ResolvedDDNS, p.PreviousDDNS) {
		return s.DNS.Remove(ctx, p.NodeID, p.PreviousDDNS)
	}
	return nil
}

// View preserves the saved selection, or derives it from the running configuration
// for installations created before editable network preferences were introduced.
func View(ctx context.Context, st provisioning.NetworkSettingsStore, dns *ddns.Service, node util.UUID, endpoint string, enabled bool) (*provisioning.NetworkSettings, error) {
	v, err := st.GetNodeNetworkSettings(ctx, node)
	if err != nil || v != nil {
		return v, err
	}
	mode := provisioning.IPv6Off
	if enabled {
		mode = provisioning.IPv6On
	}
	binding, err := dns.Current(ctx, node, endpoint)
	if err != nil {
		return nil, err
	}
	return &provisioning.NetworkSettings{OutgoingIPv6: mode, DDNS: binding}, nil
}
