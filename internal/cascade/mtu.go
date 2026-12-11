package cascade

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"laz/internal/common/atomicfile"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	awgconfig "laz/internal/common/protocol/amnezia/config"
	contract "laz/internal/common/protocol/cascade"
)

const (
	tunnelConfigPath = "/etc/amnezia/amneziawg/lz-awg-out.conf"
	maxIPMTU         = 65535
	// A conventional Ethernet ceiling for a route without a kernel MTU hint.
	// An intermediate link can still have a smaller MTU.
	unknownPathCeiling = 1500
)

var tunnelMTULine = regexp.MustCompile(`(?m)^[ \t]*MTU[ \t]*=[ \t]*([0-9]+)[ \t]*$`)

type tunnelMTUConfig struct {
	raw                    []byte
	requested, saved       int
	s4, contentPaddingHigh int
	hasRequested           bool
}

func parseTunnelMTU(raw []byte, ipv6 bool) (tunnelMTUConfig, error) {
	cfg := tunnelMTUConfig{raw: raw}
	matches := tunnelMTULine.FindAllSubmatch(raw, 2)
	if len(matches) != 1 {
		return cfg, errors.New("expected one numeric MTU in lz-awg-out configuration")
	}
	cfg.saved, _ = strconv.Atoi(string(matches[0][1]))
	cfg.requested = cfg.saved
	for _, line := range bytes.Split(raw, []byte("\n")) {
		if value, ok := strings.CutPrefix(string(line), contract.ExitMTUComment); ok {
			if cfg.hasRequested {
				return cfg, errors.New("duplicate exit MTU in lz-awg-out configuration")
			}
			cfg.requested, _ = strconv.Atoi(strings.TrimSpace(value))
			cfg.hasRequested = true
			continue
		}
		key, value, ok := strings.Cut(string(line), "=")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "S4":
			n, err := strconv.Atoi(value)
			if err != nil || !awgconfig.ValidPacketValue(n) {
				return cfg, errors.New("invalid S4 in lz-awg-out configuration")
			}
			cfg.s4 = n
		case "ContentPaddingAddition":
			if value == "(off)" {
				continue
			}
			_, high, err := awgconfig.Range(value)
			if err != nil || high > awgconfig.MaxParameterValue {
				return cfg, errors.New("invalid ContentPaddingAddition in lz-awg-out configuration")
			}
			cfg.contentPaddingHigh = int(high)
		}
	}
	if err := awgconfig.ValidateMTU(cfg.requested, ipv6); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func (cfg tunnelMTUConfig) withEffective(mtu int) []byte {
	line := fmt.Sprintf("MTU = %d", mtu)
	if !cfg.hasRequested {
		line = contract.ExitMTUComment + strconv.Itoa(cfg.requested) + "\n" + line
	}
	return tunnelMTULine.ReplaceAll(cfg.raw, []byte(line))
}

type tunnelPath struct {
	family, linkMTU, routeMTU int
	device                    string
}

func (p tunnelPath) ceiling() int {
	if p.routeMTU == 0 {
		return min(p.linkMTU, unknownPathCeiling)
	}
	return min(p.linkMTU, p.routeMTU, maxIPMTU)
}

func (cfg tunnelMTUConfig) effective(p tunnelPath, ipv6 bool) (mtu, overhead int, err error) {
	const (
		udpHeader = 8
		// 16-byte data header plus the ChaCha20-Poly1305 tag in the pinned
		// AWG 3.1 module (messages.h). S4 precedes the header (send.c).
		awgDataOverhead = 32
	)
	ipHeader := 20
	if p.family == 6 {
		ipHeader = 40
	}
	// Ordinary alignment is capped at skb's inner MTU. RandomTrailers fills
	// within the peer's UDP window, initially 500 and subsequently tracking
	// the largest data length. ContentPaddingAddition is also window-limited;
	// reserve its configured maximum without depending on the peer's history.
	overhead = ipHeader + udpHeader + awgDataOverhead + cfg.s4 + cfg.contentPaddingHigh
	mtu = min(cfg.requested, p.ceiling()-overhead)
	if err = awgconfig.ValidateMTU(mtu, ipv6); err != nil {
		return 0, overhead, fmt.Errorf("IPv%d external MTU ceiling %d minus %d bytes of Amnezia overhead: %w", p.family, p.ceiling(), overhead, err)
	}
	return mtu, overhead, nil
}

func readTunnelMTUConfig(ipv6 bool) (tunnelMTUConfig, error) {
	info, err := os.Lstat(tunnelConfigPath)
	if err != nil {
		return tunnelMTUConfig{}, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return tunnelMTUConfig{}, errors.New("unsafe lz-awg-out configuration file")
	}
	raw, err := readFile(tunnelConfigPath)
	if err != nil {
		return tunnelMTUConfig{}, err
	}
	return parseTunnelMTU(raw, ipv6)
}

func discoverTunnelPath(ctx context.Context) (tunnelPath, error) {
	var path tunnelPath
	endpoints, err := exec.CommandContext(ctx, "awg", "show", OutgoingInterface, "endpoints").Output()
	if err != nil {
		return path, fmt.Errorf("read Amnezia transport endpoint: %w", err)
	}
	fields := strings.Fields(string(endpoints))
	if len(fields) != 2 {
		return path, errors.New("expected one Amnezia transport endpoint")
	}
	endpoint, err := netip.ParseAddrPort(fields[1])
	if err != nil {
		return path, errors.New("expected a resolved Amnezia transport endpoint")
	}
	dest := endpoint.Addr().Unmap()
	path.family = 4
	if dest.Is6() {
		path.family = 6
	}
	portRaw, err := exec.CommandContext(ctx, "awg", "show", OutgoingInterface, "listen-port").Output()
	if err != nil {
		return path, fmt.Errorf("read Amnezia transport source port: %w", err)
	}
	port := strings.TrimSpace(string(portRaw))
	if source, err := strconv.ParseUint(port, 10, 16); err != nil || source == 0 {
		return path, errors.New("expected a bound Amnezia transport source port")
	}
	args := []string{fmt.Sprintf("-%d", path.family), "-j", "route", "get", dest.WithZone("").String(), "mark", fmt.Sprintf("%#x", contract.TransportMark),
		"ipproto", "udp", "sport", port, "dport", strconv.Itoa(int(endpoint.Port()))}
	if dest.Zone() != "" {
		args = append(args, "oif", dest.Zone())
	}
	raw, err := exec.CommandContext(ctx, "ip", args...).Output()
	if err != nil {
		return path, fmt.Errorf("IPv%d: no external route for Amnezia transport MTU (mark %#x): %w", path.family, contract.TransportMark, err)
	}
	var routes []struct {
		Dev     string
		Metrics []struct{ MTU int }
	}
	if err = json.Unmarshal(raw, &routes); err != nil || len(routes) != 1 {
		return path, errors.New("expected one external Amnezia route from ip route get")
	}
	path.device = routes[0].Dev
	if path.device == "" || path.device == "lo" || path.device == OutgoingInterface {
		return path, fmt.Errorf("invalid external interface for Amnezia transport: %q", path.device)
	}
	for _, metric := range routes[0].Metrics {
		if metric.MTU > 0 && (path.routeMTU == 0 || metric.MTU < path.routeMTU) {
			path.routeMTU = metric.MTU
		}
	}
	path.linkMTU, err = linkMTU(ctx, path.device)
	return path, err
}

func linkMTU(ctx context.Context, device string) (int, error) {
	raw, err := exec.CommandContext(ctx, "ip", "-j", "link", "show", "dev", device).Output()
	if err != nil {
		return 0, fmt.Errorf("ip link show dev %s: %w", device, err)
	}
	var links []struct{ MTU int }
	if err := json.Unmarshal(raw, &links); err != nil || len(links) != 1 || links[0].MTU <= 0 {
		return 0, fmt.Errorf("invalid MTU reported for %s", device)
	}
	return links[0].MTU, nil
}

func checkTunnelMTU(ctx context.Context, expected int) error {
	actual, err := linkMTU(ctx, OutgoingInterface)
	if err != nil {
		return err
	}
	if actual != expected {
		return fmt.Errorf("%s MTU verification failed: expected %d, actual %d", OutgoingInterface, expected, actual)
	}
	return nil
}

func setTunnelMTU(ctx context.Context, mtu int) error {
	args := []string{"link", "set", "dev", OutgoingInterface, "mtu", strconv.Itoa(mtu)}
	cmd := exec.CommandContext(ctx, "ip", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ip %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return checkTunnelMTU(ctx, mtu)
}

type tunnelMTUChange struct {
	config   tunnelMTUConfig
	previous int
	target   int
}

func (r Runtime) planTunnelMTU(ctx context.Context, ipv6, restore bool) (tunnelMTUChange, error) {
	var plan tunnelMTUChange
	var err error
	plan.config, err = readTunnelMTUConfig(ipv6)
	if err != nil {
		return plan, err
	}
	plan.previous, err = linkMTU(ctx, OutgoingInterface)
	if err != nil {
		return plan, err
	}
	if restore {
		// The outer operation has already restored both the live MTU and
		// the boot file. Rebuild MSS using that live value, even if a
		// manual override had differed from the saved value.
		plan.target = plan.previous
		return plan, awgconfig.ValidateMTU(plan.target, ipv6)
	}
	path, err := discoverTunnelPath(ctx)
	if err != nil {
		return plan, err
	}
	mtu, overhead, err := plan.config.effective(path, ipv6)
	if r.Output != nil {
		_, _ = fmt.Fprintf(r.Output, "%s MTU: exit=%d live=%d IPv%d via %s link=%d route-hint=%d ceiling=%d overhead=%d effective=%d\n",
			OutgoingInterface, plan.config.requested, plan.previous, path.family, path.device, path.linkMTU, path.routeMTU, path.ceiling(), overhead, mtu)
	}
	plan.target = mtu
	return plan, err
}

func (p tunnelMTUChange) apply(ctx context.Context, restore bool) error {
	if p.previous != p.target {
		if err := setTunnelMTU(ctx, p.target); err != nil {
			return err
		}
	}
	if !restore {
		raw := p.config.withEffective(p.target)
		if !bytes.Equal(raw, p.config.raw) {
			return atomicfile.WritePrivate(tunnelConfigPath, raw)
		}
	}
	return nil
}

func (p tunnelMTUChange) rollback(ctx context.Context) error {
	return errors.Join(setTunnelMTU(ctx, p.previous), atomicfile.WritePrivate(tunnelConfigPath, p.config.raw))
}
