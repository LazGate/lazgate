package uninstall

import (
	"fmt"
	"strings"

	"laz/internal/common/firewall"
	"laz/internal/common/util"
)

// UFWListenerProcedure invokes the versioned lifecycle under its host lock.
func UFWListenerProcedure(installation util.UUID, family firewall.Family, action string, port uint16, digest [32]byte, marker util.UUID) (string, error) {
	return ProtocolUFWListenerProcedure(Hysteria, installation, family, firewall.UDP, action, port, digest, marker)
}

func ProtocolUFWListenerProcedure(component Component, installation util.UUID, family firewall.Family, transport firewall.Transport, action string, port uint16, digest [32]byte, marker util.UUID) (string, error) {
	if transport != firewall.UDP && transport != firewall.TCP {
		return "", fmt.Errorf("invalid UFW listener transport")
	}
	return scopedUFWProcedure(component, installation, family, string(transport), action, port, digest, marker)
}

// OpenPlannedUFWRule carries the observed mode to the executor, which checks
// it while holding UFW's own lock.
func OpenPlannedUFWRule(component Component, installation util.UUID, flow firewall.Flow, digest [32]byte, mode firewall.UFWMode) (string, error) {
	if mode != firewall.UFWActive && mode != firewall.UFWInactive {
		return "", fmt.Errorf("invalid planned UFW mode")
	}
	script, err := UFWFlowProcedure(component, installation, flow, "open", digest, util.UUID{})
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(script, "\n") + " " + quote(string(mode)) + "\n", nil
}

// OpenSettingsUFWListener permits a verified listener of the same installation
// when a rollback already restored the socket before its UFW rule.
func OpenSettingsUFWListener(component Component, installation util.UUID, flow firewall.Flow, digest [32]byte, mode firewall.UFWMode) (string, error) {
	if flow.Direction != firewall.Incoming {
		return "", fmt.Errorf("invalid UFW settings listener")
	}
	line, err := OpenPlannedUFWRule(component, installation, flow, digest, mode)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(line, "\n") + " settings\n", nil
}

// HysteriaWebUFWProcedure admits a socket of a verified managed service or
// retires a wildcard rule after the replacement addresses were planned.
func HysteriaWebUFWProcedure(installation util.UUID, flow firewall.Flow, action string, digest [32]byte, mode firewall.UFWMode, scope string, binds []string) (string, error) {
	if flow.Transport != firewall.TCP || flow.Direction != firewall.Incoming {
		return "", fmt.Errorf("invalid Hysteria web flow")
	}
	switch action {
	case "open":
		line, err := OpenPlannedUFWRule(Hysteria, installation, flow, digest, mode)
		if err != nil {
			return "", err
		}
		return strings.TrimSuffix(line, "\n") + " " + quote(scope) + "\n", nil
	case "retire-rebound":
		if digest == [32]byte{} || mode != firewall.UFWActive && mode != firewall.UFWInactive {
			return "", fmt.Errorf("invalid Hysteria web retirement")
		}
		line, err := UFWFlowProcedure(Hysteria, installation, flow, action, digest, util.UUID{})
		if err != nil {
			return "", err
		}
		line = strings.TrimSuffix(line, "\n") + fmt.Sprintf(" %x %s", digest, quote(string(mode)))
		for _, bind := range binds {
			line += " " + quote(bind)
		}
		return line + "\n", nil
	}
	return "", fmt.Errorf("invalid Hysteria web UFW action")
}

func UFWFlowProcedure(component Component, installation util.UUID, flow firewall.Flow, action string, digest [32]byte, marker util.UUID) (string, error) {
	if flow.Direction == firewall.Routed {
		return UFWRouteProcedure(component, installation, flow, action, digest, marker)
	}
	if flow.Destination.IsValid() {
		if _, err := firewall.AllowArguments(flow); err != nil {
			return "", err
		}
		if flow.Direction != firewall.Incoming || flow.Source.IsValid() || flow.Input != "" ||
			flow.Destination.Bits() != flow.Destination.Addr().BitLen() || flow.Destination.Addr().IsLoopback() {
			return "", fmt.Errorf("invalid bound listener scope: %s", flow)
		}
		scope := "bind/" + string(flow.Transport) + "/" + flow.Destination.String()
		return scopedUFWProcedure(component, installation, flow.Family, scope, action, flow.Port, digest, marker)
	}
	return ProtocolUFWListenerProcedure(component, installation, flow.Family, flow.Transport, action, flow.Port, digest, marker)
}

func UFWRouteProcedure(component Component, installation util.UUID, flow firewall.Flow, action string, digest [32]byte, marker util.UUID) (string, error) {
	scope, err := UFWRouteScope(flow)
	if err != nil {
		return "", err
	}
	return scopedUFWProcedure(component, installation, flow.Family, scope, action, 1, digest, marker)
}

func UFWRetireRoutesProcedure(component Component, installation util.UUID, retain []firewall.Flow) (string, error) {
	return ufwRetireRoutesProcedure(component, installation, retain, "ufw-retire-routes")
}

func UFWReconcileRoutesProcedure(component Component, installation util.UUID, retain []firewall.Flow) (string, error) {
	return ufwRetireRoutesProcedure(component, installation, retain, "ufw-reconcile-routes")
}

func ufwRetireRoutesProcedure(component Component, installation util.UUID, retain []firewall.Flow, action string) (string, error) {
	path, err := ProcedureVersion.Path(component)
	if err != nil {
		return "", err
	}
	args := []string{"/bin/sh", quote(path), action, quote(installation.String())}
	for _, flow := range retain {
		scope, err := UFWRouteScope(flow)
		if err != nil {
			return "", err
		}
		args = append(args, quote(scope))
	}
	return strings.Join(args, " ") + "\n", nil
}

func UFWRouteScope(flow firewall.Flow) (string, error) {
	if _, err := firewall.AllowArguments(flow); err != nil {
		return "", err
	}
	if flow.Direction != firewall.Routed || flow.Transport != "" || flow.Port != 0 || flow.Destination.IsValid() {
		return "", fmt.Errorf("invalid VPN route scope: %s", flow)
	}
	return "route/" + flow.Input + "/" + flow.Output + "/" + flow.Source.Masked().String(), nil
}

func scopedUFWProcedure(component Component, installation util.UUID, family firewall.Family, scope, action string, port uint16, digest [32]byte, marker util.UUID) (string, error) {
	if installation.IsZero() || port == 0 || family != firewall.IPv4 && family != firewall.IPv6 {
		return "", fmt.Errorf("invalid UFW listener identity")
	}
	path, err := ProcedureVersion.Path(component)
	if err != nil {
		return "", err
	}
	args := []string{"/bin/sh", quote(path), "ufw-" + action, quote(installation.String()), fmt.Sprint(family), fmt.Sprint(port)}
	switch action {
	case "inspect", "inspect-established", "retire", "retire-unused", "retire-rebound", "retire-switch":
	case "confirm":
		if marker.IsZero() {
			return "", fmt.Errorf("missing UFW confirmation receipt")
		}
		args = append(args, quote(marker.String()))
	case "open":
		if digest == [32]byte{} {
			return "", fmt.Errorf("invalid UFW listener plan")
		}
		args = append(args, fmt.Sprintf("%x", digest))
	default:
		return "", fmt.Errorf("unknown UFW listener lifecycle action")
	}
	return strings.Join(append(args, quote(scope)), " ") + "\n", nil
}

func ListUFWRouteRecords(component Component, installation util.UUID) (string, error) {
	if installation.IsZero() {
		return "", fmt.Errorf("missing UFW installation identity")
	}
	path, err := ProcedureVersion.Path(component)
	if err != nil {
		return "", err
	}
	return "/bin/sh " + quote(path) + " ufw-list-routes " + quote(installation.String()) + "\n", nil
}
