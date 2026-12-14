package native

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"gopkg.in/ini.v1"
	"laz/internal/common/firewall"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// BootConfiguration is the parsed boot file; it contains no live mutation state.
type BootConfiguration struct {
	file    *ini.File
	Address string
}

type NetworkRules struct {
	rules         [][]string
	network, port string
	rules6        [][]string
	network6      string
}

func amneziaManagedUFW() (bool, error) {
	info, err := os.Lstat(firewall.AmneziaUFWMarker)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o644 {
		return false, fmt.Errorf("unsafe AmneziaWG UFW marker")
	}
	return true, nil
}

func (c *Client) AddIPv6Network(set *NetworkRules, address string, port int) error {
	v6, err := c.NetworkRules(address, port)
	if err != nil {
		return err
	}
	set.rules6, set.network6 = v6.rules, v6.network
	if len(v6.rules) > 1 {
		set.rules6 = v6.rules[1:]
	}
	return nil
}

// Preserve router advertisements on uplinks when becoming an IPv6 router.
const ipv6ForwardingScript = `for d in /proc/sys/net/ipv6/conf/*; do case "$d" in */all|*/default|*/lo) continue;; esac; if [ "$(cat "$d/accept_ra")" = 1 ] && [ "$(cat "$d/forwarding")" = 0 ]; then printf 2 > "$d/accept_ra"; fi; done; sysctl -w net.ipv6.conf.all.forwarding=1 >/dev/null`

func (c *Client) ReplaceAddress(ctx context.Context, address string) error {
	_, err := c.runtime.Run(ctx, c.execArgv("ip", "address", "replace", address, "dev", c.iface), nil)
	return err
}

func (c *Client) SetMTU(ctx context.Context, mtu int) error {
	if err := c.runHost(ctx, "ip", "link", "set", "dev", c.iface, "mtu", strconv.Itoa(mtu)); err != nil {
		return err
	}
	result, err := c.runtime.Run(ctx, c.execArgv("ip", "-j", "link", "show", "dev", c.iface), nil)
	if err != nil {
		return err
	}
	var links []struct{ MTU int }
	if err := json.Unmarshal([]byte(result.Stdout), &links); err != nil || len(links) != 1 || links[0].MTU != mtu {
		return fmt.Errorf("%s MTU verification failed (expected %d)", c.iface, mtu)
	}
	return nil
}

func (c *Client) ReadBootConfiguration() (BootConfiguration, error) {
	raw, err := os.ReadFile(c.bootConfigPath)
	if err != nil {
		return BootConfiguration{}, fmt.Errorf("read awg-quick config: %w", err)
	}
	cfg, err := ini.LoadSources(snapshotOptions, raw)
	if err != nil {
		return BootConfiguration{}, err
	}
	return BootConfiguration{file: cfg, Address: cfg.Section("Interface").Key("Address").String()}, nil
}

func (c *Client) NetworkRules(address string, listenPort int) (NetworkRules, error) {
	prefix, err := netip.ParsePrefix(address)
	if err != nil {
		return NetworkRules{}, err
	}
	network := prefix.Masked().String()
	port := fmt.Sprint(listenPort)
	// MASQUERADE uses the routed egress automatically; do not cache a NIC name.
	rules := [][]string{
		{"INPUT", "-p", "udp", "--dport", port, "-m", "comment", "--comment", "lazgate-awg", "-j", "ACCEPT"},
		{"FORWARD", "-i", c.iface, "-s", network, "-m", "comment", "--comment", "lazgate-awg", "-j", "ACCEPT"},
		{"FORWARD", "-o", c.iface, "-d", network, "-m", "conntrack", "--ctstate", "ESTABLISHED,RELATED", "-m", "comment", "--comment", "lazgate-awg", "-j", "ACCEPT"},
		{"POSTROUTING", "-s", network, "-m", "comment", "--comment", "lazgate-awg", "-j", "MASQUERADE"},
	}
	managed, err := amneziaManagedUFW()
	if err != nil {
		return NetworkRules{}, err
	}
	if managed {
		rules = [][]string{{"POSTROUTING", "-s", network, "!", "-o", c.iface, "-m", "comment", "--comment", "lazgate-awg", "-j", "MASQUERADE"}}
	}
	return NetworkRules{rules: rules, network: network, port: port}, nil
}

func (c *Client) InstallNetworkRules(ctx context.Context, set NetworkRules) error {
	if len(set.rules6) > 0 {
		if err := c.runHost(ctx, "sh", "-ec", ipv6ForwardingScript); err != nil {
			return err
		}
		if err := c.runHost(ctx, "sysctl", "-w", "net.ipv6.conf."+c.iface+".accept_ra=0"); err != nil {
			return err
		}
	}
	v6 := set.rules[0]
	if v6[0] == "INPUT" && c.ipv6Enabled(ctx) {
		if err := c.runHost(ctx, "ip6tables", append([]string{"-w", "5", "-C"}, v6...)...); err != nil {
			if err = c.runHost(ctx, "ip6tables", append([]string{"-w", "5", "-I"}, v6...)...); err != nil {
				return err
			}
		}
	}
	rules := set.rules
	for _, rule := range rules {
		var table []string
		if rule[0] == "POSTROUTING" {
			table = []string{"-t", "nat"}
		}
		if err := c.runHost(ctx, "iptables", append(append([]string{"-w", "5"}, table...), append([]string{"-C"}, rule...)...)...); err != nil {
			if err := c.runHost(ctx, "iptables", append(append([]string{"-w", "5"}, table...), append([]string{"-I"}, rule...)...)...); err != nil {
				return err
			}
		}
	}
	for _, rule := range set.rules6 {
		var table []string
		if rule[0] == "POSTROUTING" {
			table = []string{"-t", "nat"}
		}
		args := append([]string{"-w", "5"}, table...)
		if err := c.runHost(ctx, "ip6tables", append(append(slices.Clone(args), "-C"), rule...)...); err != nil {
			if err := c.runHost(ctx, "ip6tables", append(append(slices.Clone(args), "-I"), rule...)...); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *Client) RemoveAddress(ctx context.Context, address string) error {
	old, err := netip.ParsePrefix(address)
	if err != nil {
		return fmt.Errorf("invalid previous VPN address")
	}
	args := []string{"ip", "-4", "-o", "address", "show", "dev", c.iface}
	if old.Addr().Is6() {
		args[1] = "-6"
	}
	if c.useSudo {
		args = append([]string{"sudo", "-n"}, args...)
	}
	result, err := c.runtime.Run(ctx, args, nil)
	if err != nil {
		return err
	}
	if slices.Contains(strings.Fields(result.Stdout), old.String()) {
		if err := c.runHost(ctx, "ip", "address", "del", old.String(), "dev", c.iface); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) WriteBootNetwork(host BootConfiguration, address string, mtu int, set NetworkRules) error {
	cfg := host.file
	section := cfg.Section("Interface")
	rules := set.rules
	var up, down []string
	if len(set.rules6) > 0 {
		up = append(up, ipv6ForwardingScript)
		up = append(up, "sysctl -w net.ipv6.conf."+c.iface+".accept_ra=0 >/dev/null")
	}
	if rules[0][0] == "INPUT" {
		up = append(up, firewall.RequireDirectMode)
		up = append(up, ipv6BootHook("ip6tables -I "+strings.Join(rules[0], " ")))
		down = append(down, ipv6BootHook("ip6tables -D "+strings.Join(rules[0], " ")))
	}
	for _, rule := range rules {
		table := ""
		if rule[0] == "POSTROUTING" {
			table = "-t nat "
		}
		up = append(up, "iptables "+table+"-I "+strings.Join(rule, " "))
		down = append(down, "iptables "+table+"-D "+strings.Join(rule, " "))
	}
	for _, rule := range set.rules6 {
		table := ""
		if rule[0] == "POSTROUTING" {
			table = "-t nat "
		}
		up = append(up, "ip6tables "+table+"-I "+strings.Join(rule, " "))
		down = append(down, "ip6tables "+table+"-D "+strings.Join(rule, " "))
	}
	if _, err := os.Stat(c.bootConfigPath + ".geoip.json"); err == nil {
		// A fixed executable restores the validated snapshot without network access.
		up = append(up, "/usr/local/bin/lazgate-amnezia-agent --restore-firewall '"+strings.ReplaceAll(c.bootConfigPath+".geoip.json", "'", "'\\''")+"' --firewall-interface '"+c.iface+"'")
	}
	for key, value := range map[string]string{"Address": address, "PostUp": strings.Join(up, "; "), "PostDown": strings.Join(down, "; ")} {
		section.DeleteKey(key)
		section.Key(key).SetValue(value)
	}
	if mtu != 0 {
		section.Key("MTU").SetValue(strconv.Itoa(mtu))
	}
	section.DeleteKey("SaveConfig")
	if err := writeStateFile(c.bootConfigPath, encodeSnapshot(cfg), snapshotFile); err != nil {
		return err
	}
	return nil
}

func (c *Client) PruneNetworkRules(ctx context.Context, set NetworkRules) error {
	port := set.port
	managed := set.rules[0][0] != "INPUT"
	for _, pair := range [][2]string{{"iptables", "filter"}, {"iptables", "nat"}, {"ip6tables", "filter"}, {"ip6tables", "nat"}} {
		binary, table := pair[0], pair[1]
		network := set.network
		if binary == "ip6tables" {
			network = set.network6
		}
		if binary == "ip6tables" && !c.ipv6Enabled(ctx) {
			continue
		}
		args := []string{binary, "-w", "5", "-t", table, "-S"}
		if c.useSudo {
			args = append([]string{"sudo", "-n"}, args...)
		}
		result, err := c.runtime.Run(ctx, args, nil)
		if err != nil {
			return err
		}
		for _, line := range strings.Split(result.Stdout, "\n") {
			parts := strings.Fields(line)
			for i := range parts {
				parts[i] = strings.Trim(parts[i], `"`)
			}
			if len(parts) < 3 || parts[0] != "-A" {
				continue
			}
			owned := false
			for i := 0; i+1 < len(parts); i++ {
				if parts[i] == "--comment" && parts[i+1] == "lazgate-awg" {
					owned = true
				}
			}
			if !owned {
				continue
			}
			flag := func(key string) string {
				for i := 0; i+1 < len(parts); i++ {
					if parts[i] == key {
						return parts[i+1]
					}
				}
				return ""
			}
			// iptables -S reorders arguments and adds implicit modules (e.g. -m udp).
			keep := parts[1] == "INPUT" && flag("--dport") == port || network != "" && (parts[1] == "FORWARD" && flag("-i") == c.iface && flag("-s") == network ||
				parts[1] == "FORWARD" && flag("-o") == c.iface && flag("-d") == network ||
				parts[1] == "POSTROUTING" && flag("-s") == network && (flag("-o") == "" && !managed || managed && flag("-o") == c.iface))
			if !keep {
				parts[0] = "-D"
				if err := c.runHost(ctx, binary, append([]string{"-w", "5", "-t", table}, parts...)...); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (c *Client) ipv6Enabled(ctx context.Context) bool {
	result, err := c.runtime.Run(ctx, c.execArgv("sysctl", "-n", "net.ipv6.conf.all.disable_ipv6"), nil)
	return err == nil && strings.TrimSpace(result.Stdout) == "0"
}
func ipv6BootHook(command string) string {
	return `if [ "$(cat /proc/sys/net/ipv6/conf/all/disable_ipv6 2>/dev/null)" = 0 ]; then ` + command + `; fi`
}

// Bash 5.2 expands unquoted ampersands in awg-quick's parameter substitution.
// Test the option in the same interpreter; older Bash has no such option.
const quickSaveScript = `quick=$(command -v -- "$1") || exit 127
shift
set -- "$quick" "$@"
if shopt -u patsub_replacement 2>/dev/null; then
    set -- +O patsub_replacement "$@"
fi
exec /bin/bash "$@"`

func (c *Client) SaveBootConfiguration(ctx context.Context) error {
	if c.bootConfigPath == "" {
		return nil
	}
	// Save to a private copy first. awg-quick derives the interface from the basename.
	raw, err := os.ReadFile(c.bootConfigPath)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(filepath.Dir(c.bootConfigPath), ".awg-save-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	staged := filepath.Join(dir, filepath.Base(c.bootConfigPath))
	if err = os.WriteFile(staged, raw, 0600); err != nil {
		return err
	}
	quick := c.execArgv("awg-quick")
	argv := c.execArgv("/bin/bash", "-c", quickSaveScript, "awg-save", quick[len(quick)-1], "save", staged)
	if _, err = c.runtime.RunSecretOutput(ctx, argv); err != nil {
		return err
	}
	if c.useSudo {
		if _, err = c.runtime.Run(ctx, c.execArgv("chown", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()), staged), nil); err != nil {
			return err
		}
	}
	saved, err := os.ReadFile(staged)
	if err != nil {
		return err
	}
	if bytes.Count(saved, []byte("[Interface]")) != 1 {
		return fmt.Errorf("awg-quick save produced an invalid interface section")
	}
	return writeStateFile(c.bootConfigPath, cleanBootInstructions(saved), snapshotFile)
}

func (c *Client) runHost(ctx context.Context, binary string, args ...string) error {
	_, err := c.runtime.Run(ctx, c.execArgv(append([]string{binary}, args...)...), nil)
	return err
}
