package firewall

import (
	"fmt"
	"net/netip"
)

type Family uint8

const (
	IPv4 Family = 4
	IPv6 Family = 6
)

type Direction string

const (
	Incoming Direction = "incoming"
	Outgoing Direction = "outgoing"
	Routed   Direction = "routed"
)

type Transport string

const (
	TCP Transport = "tcp"
	UDP Transport = "udp"
)

// Flow describes a new connection. An unset network represents all addresses
// in the specified family. An unset interface represents all interfaces.
type Flow struct {
	Family      Family       `json:"family"`
	Direction   Direction    `json:"direction"`
	Transport   Transport    `json:"transport,omitempty"`
	Port        uint16       `json:"port,omitempty"`
	Source      netip.Prefix `json:"source,omitzero"`
	Destination netip.Prefix `json:"destination,omitzero"`
	Input       string       `json:"input_interface,omitempty"`
	Output      string       `json:"output_interface,omitempty"`
}

type Requirement struct {
	Component string `json:"component,omitempty"`
	Flow
	Reason string `json:"reason"`
}

func (f Flow) String() string {
	label := fmt.Sprintf("IPv%d %s", f.Family, f.Direction)
	if f.Transport != "" {
		label += " " + string(f.Transport)
	}
	if f.Port != 0 {
		label += fmt.Sprintf("/%d", f.Port)
	}
	if f.Input != "" {
		label += " in " + f.Input
	}
	if f.Output != "" {
		label += " out " + f.Output
	}
	if f.Source.IsValid() {
		label += " from " + f.Source.String()
	}
	if f.Destination.IsValid() {
		label += " to " + f.Destination.String()
	}
	return label
}

// Requirements normalizes prefixes and collapses exact duplicates, including
// a listener shared by ACME and a managed web service.
func Requirements(in []Requirement) ([]Requirement, error) {
	out := make([]Requirement, 0, len(in))
	seen := make(map[Flow]bool, len(in))
	for _, req := range in {
		if req.Family != IPv4 && req.Family != IPv6 {
			return nil, fmt.Errorf("invalid firewall IP family %d", req.Family)
		}
		if req.Direction != Incoming && req.Direction != Outgoing && req.Direction != Routed {
			return nil, fmt.Errorf("invalid firewall direction %q", req.Direction)
		}
		if req.Transport != TCP && req.Transport != UDP && (req.Transport != "" || req.Port != 0) {
			return nil, fmt.Errorf("invalid firewall transport %q", req.Transport)
		}
		for _, prefix := range []*netip.Prefix{&req.Source, &req.Destination} {
			if !prefix.IsValid() {
				continue
			}
			if prefix.Addr().Is4In6() || prefix.Addr().Is4() != (req.Family == IPv4) {
				return nil, fmt.Errorf("invalid network %s for %s", prefix, req.Flow)
			}
			*prefix = prefix.Masked()
			if prefix.Bits() == 0 {
				*prefix = netip.Prefix{}
			}
		}
		if req.Direction == Incoming && req.Output != "" || req.Direction == Outgoing && req.Input != "" {
			return nil, fmt.Errorf("invalid interfaces for %s", req.Flow)
		}
		if req.Reason == "" {
			return nil, fmt.Errorf("missing reason for %s", req.Flow)
		}
		if seen[req.Flow] {
			continue
		}
		seen[req.Flow] = true
		out = append(out, req)
	}
	return out, nil
}

// ProxyEgressRequirements describes the broad external scope of proxy modes.
// Clients select the remote address and port, so it cannot be represented as
// an allow for a fixed tunnel endpoint.
func ProxyEgressRequirements(transports []Transport, ipv6 bool) []Requirement {
	families := []Family{IPv4}
	if ipv6 {
		families = append(families, IPv6)
	}
	out := make([]Requirement, 0, len(families)*len(transports))
	for _, family := range families {
		for _, transport := range transports {
			out = append(out, Requirement{
				Flow:   Flow{Family: family, Direction: Outgoing, Transport: transport},
				Reason: "исходящие прокси-соединения к адресам и портам, выбранным клиентами",
			})
		}
	}
	return out
}
