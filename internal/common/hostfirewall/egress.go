package hostfirewall

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"laz/internal/common/domainname"
	"laz/internal/common/firewall"
	"laz/internal/common/util"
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

func installedACMEURL(ctx context.Context, run RunCommand) (string, error) {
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
	if _, err := firewallURLTarget(raw); err != nil {
		return "", err
	}
	return raw, nil
}

func inspectACMETarget(ctx context.Context, run RunCommand) (string, error) {
	url, err := installedACMEURL(ctx, run)
	if err != nil {
		return "", err
	}
	return firewallURLTarget(url)
}

// resolverFlows reads the configured nameservers. When systemd-resolved
// provides the local stub, its generated upstream list is the relevant path.
func resolverFlows(ctx context.Context, run RunCommand) ([]firewall.Requirement, error) {
	raw, err := run(ObservationContext(ctx), firewall.InspectNameservers)
	if err != nil {
		return nil, err
	}
	return firewall.ResolverRequirements(raw)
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
		results = append(results, firewall.HostEgress(addr, firewall.TCP, uint16(port), endpoint.Reason))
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
		endpoints = append(endpoints, FirewallEndpoint{target, "Download panel components"})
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
	raw, err := run(ObservationContext(ctx), firewall.InspectActiveUFWPolicy)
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

// ObserveActivationEgress distinguishes fixed management addresses from URLs
// that may resolve or redirect to a different address during future use.
func ObserveActivationEgress(ctx context.Context, run RunCommand, certificate bool, declared []FirewallEndpoint, downloads []string, ipv6 bool) ([]firewall.Requirement, []error) {
	flows, err := resolverFlows(ctx, run)
	var problems []error
	if err != nil {
		problems = append(problems, err)
	}
	inspect := func(endpoint FirewallEndpoint, followsRedirects bool) {
		observed, err := activationEndpointFlows(endpoint, firewall.TCP, followsRedirects, ipv6)
		if err != nil {
			problems = append(problems, err)
			return
		}
		flows = append(flows, observed...)
	}
	for _, endpoint := range declared {
		inspect(endpoint, false)
	}
	if certificate {
		target, err := inspectACMETarget(ctx, run)
		if err != nil {
			problems = append(problems, err)
		} else {
			inspect(FirewallEndpoint{target, "ACME"}, true)
		}
	}
	for _, base := range downloads {
		target, err := firewallURLTarget(base)
		if err != nil {
			problems = append(problems, err)
		} else {
			inspect(FirewallEndpoint{target, "Download panel components"}, true)
		}
	}
	return flows, problems
}

// AgentEndpointRequirements preserves control connections to a configured panel.
func AgentEndpointRequirements(endpoint FirewallEndpoint, ipv6 bool) ([]firewall.Requirement, error) {
	return activationEndpointFlows(endpoint, firewall.TCP, false, ipv6)
}

// A fixed endpoint can use a host-scoped allowance. Redirects and hostnames
// require existing permission for the set of addresses that may be used later.
func activationEndpointFlows(endpoint FirewallEndpoint, transport firewall.Transport, redirects, ipv6 bool) ([]firewall.Requirement, error) {
	host, text, err := net.SplitHostPort(endpoint.Address)
	if err != nil {
		return nil, fmt.Errorf("invalid address for %s", endpoint.Reason)
	}
	port, err := strconv.ParseUint(text, 10, 16)
	if err != nil || port == 0 {
		return nil, fmt.Errorf("invalid port for %s", endpoint.Reason)
	}
	if _, err := domainname.Host(host); err != nil {
		return nil, fmt.Errorf("invalid host for %s", endpoint.Reason)
	}
	if addr, err := netip.ParseAddr(host); !redirects && err == nil {
		if addr.IsLoopback() {
			return nil, nil
		}
		return []firewall.Requirement{firewall.HostEgress(addr.Unmap(), transport, uint16(port), endpoint.Reason)}, nil
	}
	flow := firewall.Requirement{Flow: firewall.Flow{Family: firewall.IPv4, Direction: firewall.Outgoing, Transport: transport, Port: uint16(port)}, Reason: endpoint.Reason}
	out := []firewall.Requirement{flow}
	if ipv6 {
		flow.Family = firewall.IPv6
		out = append(out, flow)
	}
	return out, nil
}

// HysteriaProxyEndpoint returns the control connection to a configured upstream proxy.
func HysteriaProxyEndpoint(kind, address string, ipv6 bool) ([]firewall.Requirement, error) {
	if kind == "http" {
		target, err := firewallURLTarget(address)
		if err != nil {
			return nil, err
		}
		address = target
	}
	return activationEndpointFlows(FirewallEndpoint{Address: address, Reason: "Installed Hysteria 2 " + kind + " upstream"}, firewall.TCP, false, ipv6)
}

func InstalledHysteriaCascade(ctx context.Context, run RunCommand, ipv6 bool) ([]firewall.Requirement, error) {
	raw, err := ReadInstalledNetworkConfig(ctx, run, "hysteria", "lazgate-cascade-client.yaml", "hysteria")
	if err != nil {
		return nil, err
	}
	var client struct{ Server string }
	if err := yaml.Unmarshal([]byte(raw), &client); err != nil || client.Server == "" {
		return nil, fmt.Errorf("missing Hysteria 2 cascade exit address")
	}
	return activationEndpointFlows(FirewallEndpoint{Address: client.Server, Reason: "Installed Hysteria 2 cascade exit"}, firewall.UDP, false, ipv6)
}

// VerifyActivationEgress opens new connections from the target VPS after UFW
// is live. Both HTTP probes follow redirects and verify TLS using the host CA.
func VerifyActivationEgress(ctx context.Context, run RunCommand, releaseManifest string) error {
	acme, err := installedACMEURL(ctx, run)
	if err != nil {
		return err
	}
	for _, probe := range []struct{ name, url, protocols string }{{"ACME", acme, "=http,https"}, {"release manifest", releaseManifest, "=https"}} {
		script := "curl --noproxy '*' --fail --silent --show-error --location --max-redirs 8 --max-time 12 --proto " + util.ShellQuote(probe.protocols) + " --proto-redir " + util.ShellQuote(probe.protocols) + " --output /dev/null --write-out '%{http_code}' -- " + util.ShellQuote(probe.url)
		out, err := run(ObservationContext(ctx), script)
		if err != nil {
			return fmt.Errorf("%s HTTP verification: %w", probe.name, err)
		}
		if strings.TrimSpace(out) != "200" {
			return fmt.Errorf("%s HTTP verification returned %s", probe.name, strings.TrimSpace(out))
		}
	}
	return nil
}
