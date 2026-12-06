package firewall

import (
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
)

var firewallInterfaceName = regexp.MustCompile(`^[a-zA-Z0-9._:-]{1,15}$`)

// AllowArguments renders one family-specific allow in UFW CLI syntax. For an
// unbound address use the explicit zero prefix: UFW treats "any" on both
// endpoints as a request to create rules for both families.
func AllowArguments(flow Flow) ([]string, error) {
	normalized, err := Requirements([]Requirement{{Flow: flow, Reason: "UFW allow"}})
	if err != nil {
		return nil, err
	}
	flow = normalized[0].Flow
	for _, name := range []string{flow.Input, flow.Output} {
		if name != "" && (!firewallInterfaceName.MatchString(name) || name[0] == '-') {
			return nil, fmt.Errorf("invalid interface for %s", flow)
		}
	}
	var args []string
	switch flow.Direction {
	case Incoming:
		if flow.Port == 0 || flow.Transport == "" {
			return nil, fmt.Errorf("a listener requires a protocol and port: %s", flow)
		}
		args = []string{"allow", "in"}
		if flow.Input != "" {
			args = append(args, "on", flow.Input)
		}
	case Outgoing:
		if flow.Port == 0 || !flow.Destination.IsValid() {
			return nil, fmt.Errorf("outgoing proxy access requires an explicitly scoped permission: %s", flow)
		}
		args = []string{"allow", "out"}
		if flow.Output != "" {
			args = append(args, "on", flow.Output)
		}
	case Routed:
		if flow.Input == "" || !flow.Source.IsValid() || flow.Output == "" {
			return nil, fmt.Errorf("routing requires a source network and both interfaces: %s", flow)
		}
		args = []string{"route", "allow", "in", "on", flow.Input, "out", "on", flow.Output}
	}
	if flow.Transport != "" {
		args = append(args, "proto", string(flow.Transport))
	}
	args = append(args, "from", ufwNetwork(flow.Family, flow.Source), "to", ufwNetwork(flow.Family, flow.Destination))
	if flow.Port != 0 {
		args = append(args, "port", strconv.Itoa(int(flow.Port)))
	}
	return args, nil
}

func ufwNetwork(family Family, prefix netip.Prefix) string {
	if prefix.IsValid() {
		return prefix.String()
	}
	if family == IPv6 {
		return "::/0"
	}
	return "0.0.0.0/0"
}
