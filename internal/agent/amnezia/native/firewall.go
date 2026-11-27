package native

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"io"
	"laz/internal/common/protocol/netpolicy"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

type FirewallExecutor func(context.Context, []string, []byte) error

type FirewallState struct {
	ProtectInternal bool
	Cache           map[string]CountryNetworks
	Countries       []string
	IPv4            []string
	IPv6            []string
	UpdatedAt       time.Time
}

type CountryNetworks struct{ IPv4, IPv6 []string }

func (c *Client) ReadFirewall() (FirewallState, error) {
	var state FirewallState
	raw, err := os.ReadFile(c.FirewallPath())
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	err = json.Unmarshal(raw, &state)
	return state, err
}

func (c *Client) WithFirewallLock(ctx context.Context, action func() error) error {
	file, err := os.OpenFile(c.FirewallPath()+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	for {
		err = unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			break
		}
		if err != unix.EWOULDBLOCK {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	defer unix.Flock(int(file.Fd()), unix.LOCK_UN)
	return action()
}

func (c *Client) DownloadCountry(ctx context.Context, code string, v6 bool) ([]string, error) {
	base := "https://www.ipdeny.com/ipblocks/data/aggregated/"
	if v6 {
		base = "https://www.ipdeny.com/ipv6/ipaddresses/aggregated/"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+strings.ToLower(code)+"-aggregated.zone", nil)
	if err != nil {
		return nil, err
	}
	client := c.geoHTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	response, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GeoIP %s: %w", code, err)
	}
	defer response.Body.Close()
	// Some countries have no allocations in one address family. Do not interpret
	// network errors or malformed responses as an empty list.
	if response.StatusCode == http.StatusNotFound && v6 {
		return []string{}, nil
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GeoIP %s: HTTP %d", code, response.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, (8<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > 8<<20 {
		return nil, fmt.Errorf("GeoIP %s: list too large", code)
	}
	networks, err := ParseCountryList(string(raw), v6)
	if err != nil {
		return nil, fmt.Errorf("GeoIP %s: %w", code, err)
	}
	return networks, nil
}

func ParseCountryList(raw string, v6 bool) ([]string, error) {
	result := []string{}
	scanner := bufio.NewScanner(strings.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		prefix, err := netip.ParsePrefix(line)
		if err != nil || prefix.Addr().Is6() != v6 || prefix.Addr().Is4In6() || prefix.Bits() == 0 {
			return nil, fmt.Errorf("invalid IPv%d network in country list", map[bool]int{false: 4, true: 6}[v6])
		}
		result = append(result, prefix.Masked().String())
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(result) == 0 {
		return nil, errors.New("empty country list")
	}
	slices.Sort(result)
	return slices.Compact(result), nil
}

func (c *Client) InstallFirewall(ctx context.Context, state FirewallState) error {
	if !regexp.MustCompile(`^[a-zA-Z0-9_-]{1,15}$`).MatchString(c.iface) {
		return errors.New("invalid VPN interface")
	}
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(c.iface)))[:12]
	type family struct {
		name     string
		temp     string
		family   string
		binary   string
		networks []string
	}
	families := []family{
		{"lz" + hash + "4", "lz" + hash + "4tmp", "inet", "iptables", state.IPv4},
		{"lz" + hash + "6", "lz" + hash + "6tmp", "inet6", "ip6tables", state.IPv6},
	}
	if state.ProtectInternal {
		for _, cidr := range netpolicy.InternalNetworks() {
			prefix := netip.MustParsePrefix(cidr)
			index := 0
			if prefix.Addr().Is6() {
				index = 1
			}
			families[index].networks = append(slices.Clone(families[index].networks), cidr)
		}
	}
	// Prepare both families before either active set changes.
	for _, f := range families {
		for _, name := range []string{f.name, f.temp} {
			if err := c.runFirewall(ctx, []string{"ipset", "create", name, "hash:net", "family", f.family, "maxelem", "1048576", "-exist"}, nil); err != nil {
				return fmt.Errorf("prepare ipset (install ipset and its kernel modules): %w", err)
			}
		}
		if err := c.runFirewall(ctx, []string{"ipset", "flush", f.temp}, nil); err != nil {
			return err
		}
		var batch strings.Builder
		for _, network := range f.networks {
			prefix, err := netip.ParsePrefix(network)
			if err != nil || prefix.Bits() == 0 || prefix.Addr().Is6() != (f.family == "inet6") {
				return errors.New("invalid cached GeoIP network")
			}
			fmt.Fprintf(&batch, "add %s %s\n", f.temp, prefix.Masked())
		}
		if err := c.runFirewall(ctx, []string{"ipset", "restore", "-exist"}, []byte(batch.String())); err != nil {
			return err
		}
	}
	for _, f := range families {
		if err := c.runFirewall(ctx, []string{"ipset", "swap", f.temp, f.name}, nil); err != nil {
			return err
		}
	}
	for _, f := range families {
		// INPUT also covers addresses assigned to this VPS. Matching the ingress
		// interface leaves SSH, agent traffic and other VPNs untouched.
		for _, chain := range []string{"INPUT", "FORWARD"} {
			rule := []string{chain, "-i", c.iface, "-m", "set", "--match-set", f.name, "dst", "-m", "comment", "--comment", "lazgate-awg-geoip", "-j", "DROP"}
			// Insert at the head even when a prior copy exists: an earlier ACCEPT or
			// ESTABLISHED rule must not bypass a newly selected country.
			if err := c.runFirewall(ctx, append([]string{f.binary, "-w", "5", "-I"}, rule...), nil); err != nil {
				return err
			}
			// Remove older duplicate copies by line number while keeping the first.
			// The dedicated hook is called once per configuration change; duplicate
			// cleanup is performed by the small shell loop below.
			script := `set -eu
bin=$1; chain=$2; iface=$3; setname=$4
lines=$("$bin" -w 5 -n -L "$chain" --line-numbers | awk -v s="$setname" 'index($0,"match-set "s" dst") {print $1}' | sort -rn)
for n in $lines; do
 if [ "$n" -gt 1 ]; then "$bin" -w 5 -D "$chain" "$n"; fi
done`
			if err := c.runFirewall(ctx, []string{"sh", "-c", script, "geoip", f.binary, chain, c.iface, f.name}, nil); err != nil {
				return err
			}
		}
	}
	for _, f := range families {
		if err := c.runFirewall(ctx, []string{"ipset", "flush", f.temp}, nil); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) FirewallPath() string {
	if c.firewallStatePath != "" {
		return c.firewallStatePath
	}
	return c.bootConfigPath + ".geoip.json"
}

func (c *Client) runFirewall(ctx context.Context, args []string, input []byte) error {
	if c.firewallExecute != nil {
		return c.firewallExecute(ctx, args, input)
	}
	if c.useSudo {
		args = append([]string{"sudo", "-n"}, args...)
	}
	_, err := c.runtime.Run(ctx, args, input)
	return err
}

func (c *Client) SaveFirewall(state FirewallState) error {
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return writeStateFile(c.FirewallPath(), raw, firewallFile)
}

func (c *Client) BootConfigEnabled() bool { return c.bootConfigPath != "" }
