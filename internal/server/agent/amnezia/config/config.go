package amneziaconfig

import (
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/net/idna"

	awgconfig "laz/internal/common/protocol/amnezia/config"
	"laz/internal/server/common/model"
)

const (
	DefaultDNS                   = "1.1.1.1, 1.0.0.1"
	DefaultMTU                   = 1376
	DefaultPersistentKeepalive   = 25
	DefaultClientRouteAllowedIPs = "0.0.0.0/0"
	DefaultAssignedPrefix        = 32
	DefaultServerIPv4            = "10.8.1.1"
	DefaultClientIPv4CIDR        = "10.8.1.0/24"
	DefaultFirstClientIPv4       = "10.8.1.2"
	DefaultLastClientIPv4        = "10.8.1.254"
)

func ValidateNodeConfig(config model.AmneziaWGNodeConfig) error {
	if config.OutgoingIPv6 && config.MTU != 0 && config.MTU < 1280 {
		return fmt.Errorf("IPv6 requires MTU of at least 1280")
	}
	config.ServerIPv4 = DefaultString(config.ServerIPv4, DefaultServerIPv4)
	config.ClientIPv4CIDR = DefaultString(config.ClientIPv4CIDR, DefaultClientIPv4CIDR)
	config.FirstClientIPv4 = DefaultString(config.FirstClientIPv4, DefaultFirstClientIPv4)
	config.LastClientIPv4 = DefaultString(config.LastClientIPv4, DefaultLastClientIPv4)
	if _, err := ValidateEndpointHost(config.EndpointHost); err != nil {
		return err
	}
	if err := ValidatePort("endpoint port", config.EndpointPort); err != nil {
		return err
	}
	if err := ValidatePort("listen port", DefaultInt(config.ListenPort, config.EndpointPort)); err != nil {
		return err
	}
	if _, err := ValidateIPv4Address("server IPv4", config.ServerIPv4); err != nil {
		return err
	}
	if err := validateIPv4Pool(config); err != nil {
		return err
	}
	if _, err := ValidateDNS(DefaultString(config.DNS, DefaultDNS)); err != nil {
		return err
	}
	mtu := DefaultInt(config.MTU, DefaultMTU)
	if mtu < 1 || mtu > awgconfig.MaxParameterValue {
		return fmt.Errorf("amneziawg MTU must be between 1 and %d", awgconfig.MaxParameterValue)
	}
	keepalive := config.PersistentKeepalive
	if keepalive < 0 || keepalive > awgconfig.MaxParameterValue {
		return fmt.Errorf("amneziawg persistent keepalive must be between 0 and %d", awgconfig.MaxParameterValue)
	}
	if _, err := ValidateAllowedRoutes(DefaultString(config.ClientRouteAllowedIPs, DefaultClientRouteAllowedIPs)); err != nil {
		return err
	}
	if _, err := ValidateConfigValue("server private key", config.ServerPrivateKey); err != nil {
		return err
	}
	if _, err := ValidateConfigValue("server public key", config.ServerPublicKey); err != nil {
		return err
	}
	return validateAmneziaWGParameters(config)
}

func validateAmneziaWGParameters(config model.AmneziaWGNodeConfig) error {
	var timings map[string]string
	if config.TimingsJSON != "" {
		if err := json.Unmarshal([]byte(config.TimingsJSON), &timings); err != nil {
			return fmt.Errorf("invalid timings")
		}
	}
	if err := awgconfig.Validate([4]string{config.H1, config.H2, config.H3, config.H4}, [5]string{config.I1, config.I2, config.I3, config.I4, config.I5}, config.ContentPaddingAddition, timings); err != nil {
		return err
	}
	if err := awgconfig.ValidateHeaderProtectionKey(config.HeaderProtectionKey); err != nil {
		return fmt.Errorf("amneziawg %w", err)
	}
	if err := awgconfig.ValidateHeaderProtectionPadding(config.HeaderProtectionKey != "", [4]int{config.S1, config.S2, config.S3, config.S4}); err != nil {
		return fmt.Errorf("amneziawg %w", err)
	}
	values := []struct {
		name  string
		value int
	}{
		{"jc", config.JC}, {"jmin", config.JMin}, {"jmax", config.JMax},
		{"s1", config.S1}, {"s2", config.S2}, {"s3", config.S3}, {"s4", config.S4},
	}
	for _, item := range values {
		if err := awgconfig.ValidatePacketValue(item.name, item.value); err != nil {
			return fmt.Errorf("amneziawg %s must be between 1 and %d", item.name, awgconfig.MaxParameterValue)
		}
	}
	if err := awgconfig.ValidateJunkRange(config.JMin, config.JMax); err != nil {
		return fmt.Errorf("amneziawg jmin must be <= jmax")
	}
	return nil
}

func validateIPv4Pool(config model.AmneziaWGNodeConfig) error {
	_, network, err := net.ParseCIDR(strings.TrimSpace(config.ClientIPv4CIDR))
	if err != nil || network.IP.To4() == nil {
		return fmt.Errorf("amneziawg client IPv4 CIDR must be an IPv4 network")
	}
	server := net.ParseIP(strings.TrimSpace(config.ServerIPv4)).To4()
	first := net.ParseIP(strings.TrimSpace(config.FirstClientIPv4)).To4()
	last := net.ParseIP(strings.TrimSpace(config.LastClientIPv4)).To4()
	if server == nil || first == nil || last == nil {
		return fmt.Errorf("amneziawg IPv4 pool requires valid server, first client and last client addresses")
	}
	if !network.Contains(server) || !network.Contains(first) || !network.Contains(last) {
		return fmt.Errorf("amneziawg server and client IPv4 addresses must belong to client IPv4 CIDR")
	}
	if bytesCompareIPv4(first, last) > 0 {
		return fmt.Errorf("amneziawg first client IPv4 must not exceed last client IPv4")
	}
	return nil
}

func bytesCompareIPv4(a, b net.IP) int {
	for i := 0; i < net.IPv4len; i++ {
		if a[i] < b[i] {
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
	}
	return 0
}

func ValidateConfigValue(label string, value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", fmt.Errorf("amneziawg config requires %s", label)
	}
	if hasControlChar(trimmed) {
		return "", fmt.Errorf("amneziawg %s contains control characters", label)
	}
	return trimmed, nil
}

func ValidateEndpointHost(value string) (string, error) {
	host, err := ValidateConfigValue("endpoint host", value)
	if err != nil {
		return "", err
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.String(), nil
	}
	name, err := idna.Lookup.ToASCII(strings.TrimSuffix(host, "."))
	if err != nil || len(name) > 253 || regexp.MustCompile(`^[0-9.]+$`).MatchString(name) {
		return "", fmt.Errorf("invalid endpoint domain")
	}
	for _, label := range strings.Split(name, ".") {
		if !regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`).MatchString(label) {
			return "", fmt.Errorf("invalid endpoint domain")
		}
	}
	return name, nil
}

func ValidatePort(label string, port int) error {
	if err := awgconfig.ValidatePort(port); err != nil {
		return fmt.Errorf("amneziawg %s %w", label, err)
	}
	return nil
}

func ValidateIPv4Address(label string, value string) (string, error) {
	ipText, err := ValidateConfigValue(label, value)
	if err != nil {
		return "", err
	}
	if strings.Contains(ipText, ":") {
		return "", fmt.Errorf("amneziawg %s must be dotted IPv4", label)
	}
	ip := net.ParseIP(ipText)
	if ip == nil || ip.To4() == nil {
		return "", fmt.Errorf("amneziawg %s must be IPv4", label)
	}
	return ipText, nil
}

func ValidateDNS(value string) (string, error) {
	entries := splitCSV(value)
	if len(entries) == 0 {
		return "", fmt.Errorf("amneziawg DNS requires at least one IP address")
	}
	for _, entry := range entries {
		if ip := net.ParseIP(entry); ip == nil {
			return "", fmt.Errorf("amneziawg DNS entry must be an IP address")
		}
	}
	return strings.Join(entries, ", "), nil
}

func ValidateAllowedRoutes(value string) (string, error) {
	routes := splitCSV(value)
	if len(routes) == 0 {
		return "", fmt.Errorf("amneziawg allowed routes require at least one IPv4 CIDR")
	}
	for _, route := range routes {
		ip, cidr, err := net.ParseCIDR(route)
		if err != nil || ip == nil || cidr == nil {
			return "", fmt.Errorf("amneziawg allowed route %q must be a CIDR", route)
		}
	}
	return strings.Join(routes, ", "), nil
}

func splitCSV(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func hasControlChar(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func DefaultString(value string, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return strings.TrimSpace(value)
}

func DefaultInt(value, fallback int) int {
	if value == 0 {
		return fallback
	}
	return value
}
