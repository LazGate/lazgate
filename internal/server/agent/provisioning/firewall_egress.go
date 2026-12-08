package provisioning

import (
	"context"
	"errors"
	"fmt"
	"laz/internal/common/util"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"laz/internal/common/domainname"
	"laz/internal/common/firewall"
)

const defaultACMEDirectory = "https://acme-v02.api.letsencrypt.org/directory"

type FirewallEndpoint struct {
	Address string
	Reason  string
}

func firewallURLTarget(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil {
		return "", fmt.Errorf("некорректный адрес HTTP(S) для проверки UFW")
	}
	port := u.Port()
	switch u.Scheme {
	case "https":
		if port == "" {
			port = "443"
		}
	case "http":
		if port == "" {
			port = "80"
		}
	default:
		return "", fmt.Errorf("неподдерживаемая схема исходящего адреса UFW")
	}
	return net.JoinHostPort(u.Hostname(), port), nil
}

func inspectACMETarget(ctx context.Context, run RunCommand) (string, error) {
	raw, err := run(ObservationContext(ctx), `set -eu
file=/etc/letsencrypt/cli.ini
if test -e "$file" || test -L "$file"; then
 test -r "$file"
 awk -F= '/^[[:space:]]*server[[:space:]]*=/ {sub(/^[^=]*=[[:space:]]*/, ""); sub(/[[:space:]]*#.*$/, ""); print}' "$file"
fi
`)
	if err != nil {
		return "", err
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = defaultACMEDirectory
	}
	if strings.ContainsAny(raw, "\r\n") {
		return "", fmt.Errorf("неоднозначный адрес каталога ACME в конфигурации Certbot")
	}
	return firewallURLTarget(raw)
}

// resolverFlows reads the configured nameservers. When systemd-resolved
// provides the local stub, its generated upstream list is the relevant path.
func resolverFlows(ctx context.Context, run RunCommand) ([]firewall.Requirement, error) {
	raw, err := run(ObservationContext(ctx), `set -eu
file=/etc/resolv.conf
if test "$(readlink -f "$file")" = /run/systemd/resolve/stub-resolv.conf; then
 file=/run/systemd/resolve/resolv.conf
fi
test -r "$file"
awk '$1 == "nameserver" { print $2 }' "$file"
`)
	if err != nil {
		return nil, err
	}
	var out []firewall.Requirement
	var local bool
	for _, value := range strings.Fields(raw) {
		address, err := netip.ParseAddr(value)
		if err != nil {
			return nil, fmt.Errorf("не удалось определить адрес DNS для проверки UFW")
		}
		address = address.Unmap()
		if address.IsLoopback() {
			local = true
			continue
		}
		for _, protocol := range []firewall.Transport{firewall.UDP, firewall.TCP} {
			out = append(out, scopedEgress(address, protocol, 53, "системный DNS-резолвер"))
		}
	}
	if len(out) == 0 && !local {
		return nil, fmt.Errorf("адреса системного DNS-резолвера не найдены")
	}
	if len(out) == 0 && local {
		return nil, fmt.Errorf("локальный DNS-резолвер: адреса его внешних серверов неизвестны")
	}
	return out, nil
}

func scopedEgress(addr netip.Addr, transport firewall.Transport, port uint16, reason string) firewall.Requirement {
	family := firewall.IPv4
	if addr.Is6() {
		family = firewall.IPv6
	}
	var iface string
	if addr.Zone() != "" {
		iface = addr.Zone()
		addr = addr.WithZone("")
	}
	return firewall.Requirement{Flow: firewall.Flow{Direction: firewall.Outgoing, Family: family, Transport: transport, Port: port,
		Destination: netip.PrefixFrom(addr, addr.BitLen()), Output: iface}, Reason: reason}
}

func endpointFlows(ctx context.Context, run RunCommand, endpoint FirewallEndpoint) ([]firewall.Requirement, error) {
	host, portText, err := net.SplitHostPort(endpoint.Address)
	if err != nil {
		return nil, fmt.Errorf("неизвестный адрес для %s: %w", endpoint.Reason, err)
	}
	port, err := strconv.ParseUint(portText, 10, 16)
	if err != nil || port == 0 {
		return nil, fmt.Errorf("некорректный порт для %s", endpoint.Reason)
	}
	host, err = domainname.Host(host)
	if err != nil {
		return nil, err
	}
	addresses := []string{host}
	if _, err := netip.ParseAddr(host); err != nil {
		raw, err := run(ObservationContext(ctx), "LC_ALL=C timeout 6s getent ahosts "+util.ShellQuote(host))
		if err != nil {
			return nil, fmt.Errorf("исходящее соединение %s (%s): DNS с VPS недоступен: %w", endpoint.Reason, host, err)
		}
		addresses = nil
		for _, line := range strings.Split(raw, "\n") {
			if fields := strings.Fields(line); len(fields) > 0 {
				addresses = append(addresses, fields[0])
			}
		}
	}
	if len(addresses) == 0 {
		return nil, fmt.Errorf("не удалось определить адрес для %s (%s)", endpoint.Reason, host)
	}
	var results []firewall.Requirement
	for _, value := range addresses {
		addr, err := netip.ParseAddr(value)
		if err != nil {
			return nil, fmt.Errorf("неизвестный адрес %s для %s", value, endpoint.Reason)
		}
		addr = addr.Unmap()
		if addr.IsLoopback() {
			continue
		}
		results = append(results, scopedEgress(addr, firewall.TCP, uint16(port), endpoint.Reason))
	}
	return results, nil
}

func ObserveInstallationEgress(ctx context.Context, run RunCommand, certificate bool, declared []FirewallEndpoint, downloads []string) (flows []firewall.Requirement, observations []error) {
	dns, err := resolverFlows(ctx, run)
	if err != nil {
		observations = append(observations, err)
	}
	flows = append(flows, dns...)

	endpoints := append([]FirewallEndpoint(nil), declared...)
	if certificate {
		target, err := inspectACMETarget(ctx, run)
		if err != nil {
			observations = append(observations, fmt.Errorf("исходящее ACME: %w", err))
		} else {
			endpoints = append(endpoints, FirewallEndpoint{target, "сервер ACME для выпуска и продления сертификата"})
		}
	}
	for _, base := range downloads {
		target, err := firewallURLTarget(base)
		if err != nil {
			observations = append(observations, err)
			continue
		}
		endpoints = append(endpoints, FirewallEndpoint{target, "загрузка компонентов LazGate"})
	}
	for _, endpoint := range endpoints {
		resolved, err := endpointFlows(ctx, run, endpoint)
		if err != nil {
			observations = append(observations, err)
			continue
		}
		flows = append(flows, resolved...)
	}
	return flows, observations
}

// CheckACMEEgress checks DNS and the active CA directory before attempting a
// managed certificate. Installations can retain their Certbot server override.
func CheckACMEEgress(ctx context.Context, run RunCommand) error {
	raw, err := run(ObservationContext(ctx), firewall.InspectUFWPolicy)
	if err != nil {
		return err
	}
	policy, err := firewall.ParseUFWPolicy(raw)
	if err != nil || policy.Mode != firewall.UFWActive {
		return err
	}
	requirements, problems := ObserveInstallationEgress(ctx, run, true, nil, nil)
	if policy.RestrictedOutput() && len(problems) > 0 {
		return fmt.Errorf("исходящий трафик для выпуска сертификата: %w", errors.Join(problems...))
	}
	plan, err := firewall.PlanUFW(policy, requirements)
	if err != nil {
		return err
	}
	for _, entry := range plan {
		if entry.Blocked() {
			return fmt.Errorf("UFW для %s: %s (%s)", entry.Flow, entry.Detail, entry.Reason)
		}
	}
	return nil
}
