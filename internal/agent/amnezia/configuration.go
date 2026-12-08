package amnezia

import (
	"context"
	"errors"
	"fmt"
	agentcommon "laz/internal/agent/common"
	"net"
	"net/netip"
	"regexp"
	"strings"
	"sync"

	commonproto "laz/generated/nodeproto/agentcommon"
	amneziaproto "laz/generated/nodeproto/amnezia"
	tools "laz/internal/agent/amnezia/native"
	awgconfig "laz/internal/common/protocol/amnezia/config"
)

const SentinelAllowedIP = "0.0.0.0/32"

var base64ishSecret = regexp.MustCompile(`[A-Za-z0-9+/]{20,}={0,2}`)

type Configuration struct {
	tools.InterfaceConfig
	ProtectInternal          bool
	BlockedCountries         []string
	Address, ReplacedAddress string
	MTU                      int
	IPv6Address              string
	ReplacedIPv6Address      string
}

type Tools interface {
	ShowDump(ctx context.Context) (tools.InterfaceState, error)
	SetPeer(ctx context.Context, publicKey string, opts tools.PeerOptions) error
	RemovePeer(ctx context.Context, publicKey string) error
	SetInterfaceConfig(ctx context.Context, config Configuration) error
}

type Reconciler struct {
	tools Tools
}

func newConfiguration(t Tools) *Reconciler {
	return &Reconciler{tools: t}
}

func (r *Reconciler) EditServerConfig(ctx context.Context, command *amneziaproto.EditServerConfig) *commonproto.ServerConfigApplyResult {
	res := serverConfigResultFor(command)
	if r == nil || r.tools == nil {
		res.Status = "failed"
		res.Error = "AmneziaWG tools are not configured"
		return res
	}
	if command == nil {
		res.Status = "rejected"
		res.Error = "edit server config command is required"
		return res
	}
	content := command.GetServerConfig()
	config, err := interfaceConfigFromProto(content)
	if err != nil {
		res.Status = "rejected"
		res.Error = err.Error()
		res.Failure = agentcommon.ConfigFailure(commonproto.ServerConfigFailure_VALIDATE, 0, err)
		return res
	}
	if err := r.tools.SetInterfaceConfig(ctx, config); err != nil {
		res.Status = "failed"
		res.Error = sanitize(err)
		res.Failure = agentcommon.ConfigFailure(commonproto.ServerConfigFailure_VALIDATE, config.ListenPort, err)
		return res
	}
	runtime, err := r.tools.ShowDump(ctx)
	if err != nil || int(runtime.ListenPort) != config.ListenPort {
		res.Status = "failed"
		res.Error = "AmneziaWG runtime listen port verification failed"
		res.Failure = &commonproto.ServerConfigFailure{Phase: commonproto.ServerConfigFailure_VERIFY, UdpPort: uint32(config.ListenPort)}
		return res
	}
	res.Status = "applied"
	res.AppliedRevision = command.GetRevision()
	return res
}

func interfaceConfigFromProto(content *amneziaproto.ServerConfig) (Configuration, error) {
	if content == nil {
		return Configuration{}, fmt.Errorf("server_config is required")
	}
	config := Configuration{InterfaceConfig: tools.InterfaceConfig{
		HeaderProtectionKey:    content.GetHeaderProtectionKey(),
		ContentPaddingAddition: content.GetContentPaddingAddition(),
		PrivateKey:             strings.TrimSpace(content.GetServerPrivateKey()),
		JC:                     int(content.GetJc()), JMin: int(content.GetJmin()), JMax: int(content.GetJmax()),
		S1: int(content.GetS1()), S2: int(content.GetS2()), S3: int(content.GetS3()), S4: int(content.GetS4()),
		H1: content.GetH1(), H2: content.GetH2(), H3: content.GetH3(), H4: content.GetH4(),
		I1: content.GetI1(), I2: content.GetI2(), I3: content.GetI3(), I4: content.GetI4(), I5: content.GetI5(),
		Timings: content.GetTimings(), RandomTrailers: content.GetRandomTrailers(), DisableCookies: content.GetDisableCookies(),
	}, ProtectInternal: content.GetProtectInternal(), BlockedCountries: content.GetBlockedCountries(), ReplacedAddress: content.GetReplacedIpv4Address()}
	countries, err := awgconfig.NormalizeCountries(config.BlockedCountries)
	if err != nil {
		return Configuration{}, err
	}
	config.BlockedCountries = countries
	if config.PrivateKey == "" || strings.ContainsAny(config.PrivateKey, "\r\n\x00") {
		return Configuration{}, fmt.Errorf("server_config.server_private_key is invalid")
	}
	serverIP := net.ParseIP(strings.TrimSpace(content.GetServerIpv4())).To4()
	_, network, err := net.ParseCIDR(strings.TrimSpace(content.GetClientIpv4Cidr()))
	if serverIP == nil || err != nil || network.IP.To4() == nil || !network.Contains(serverIP) {
		return Configuration{}, fmt.Errorf("server_config server IPv4 and client IPv4 CIDR are invalid")
	}
	ones, bits := network.Mask.Size()
	if bits != 32 || ones < 1 {
		return Configuration{}, fmt.Errorf("server_config client IPv4 CIDR is invalid")
	}
	config.Address = serverIP.String() + "/" + fmt.Sprintf("%d", ones)
	config.IPv6Address = content.GetIpv6Address()
	config.ReplacedIPv6Address = content.GetReplacedIpv6Address()
	if config.IPv6Address != "" {
		p, err := netip.ParsePrefix(config.IPv6Address)
		if err != nil || !p.Addr().Is6() || !p.Addr().IsPrivate() || p.Bits() != 64 {
			return Configuration{}, fmt.Errorf("invalid IPv6 tunnel address")
		}
	}
	config.MTU = int(content.GetMtu())
	if err := awgconfig.ValidateMTU(config.MTU, config.IPv6Address != ""); err != nil {
		return Configuration{}, err
	}
	config.ListenPort = int(content.GetListenPort())
	if err := awgconfig.ValidatePort(config.ListenPort); err != nil {
		return Configuration{}, fmt.Errorf("server_config.listen_port %w", err)
	}
	values := map[string]int{
		"jc": config.JC, "jmin": config.JMin, "jmax": config.JMax,
		"s1": config.S1, "s2": config.S2, "s3": config.S3, "s4": config.S4,
	}
	for name, value := range values {
		if err := awgconfig.ValidatePacketValue(name, value); err != nil {
			if err.BelowMinimum {
				return Configuration{}, fmt.Errorf("server_config.%s must be greater than zero", err.Field)
			}
			return Configuration{}, fmt.Errorf("server_config.%s must be <= %d", err.Field, awgconfig.MaxParameterValue)
		}
	}
	if err := awgconfig.Validate([4]string{config.H1, config.H2, config.H3, config.H4}, [5]string{config.I1, config.I2, config.I3, config.I4, config.I5}, config.ContentPaddingAddition, config.Timings); err != nil {
		return Configuration{}, err
	}
	if err := awgconfig.ValidateJunkRange(config.JMin, config.JMax); err != nil {
		return Configuration{}, fmt.Errorf("server_config.jmin must be <= server_config.jmax")
	}
	if err := awgconfig.ValidateHeaderProtectionPadding(config.HeaderProtectionKey != "", [4]int{config.S1, config.S2, config.S3, config.S4}); err != nil {
		return Configuration{}, fmt.Errorf("server_config %w", err)
	}
	return config, nil
}

func serverConfigResultFor(command *amneziaproto.EditServerConfig) *commonproto.ServerConfigApplyResult {
	res := &commonproto.ServerConfigApplyResult{Status: "applied"}
	if command != nil {
		res.NodeId = command.GetNodeId()
		res.DesiredRevision = command.GetRevision()
	}
	return res
}

func sanitize(v any) string {
	msg := fmt.Sprint(v)
	msg = base64ishSecret.ReplaceAllString(msg, "[redacted]")
	return strings.ReplaceAll(msg, "\n", " ")
}

// localVPN owns local scenario ordering and serializes mutations across settings,
// credentials, restart, and periodic firewall refresh.
type localVPN struct {
	*tools.Client
	mu sync.Mutex
}

func (f *localVPN) SetInterfaceConfig(ctx context.Context, config Configuration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	command, err := f.PrepareInterface(config.InterfaceConfig)
	if err != nil {
		return err
	}
	if _, _, err := net.ParseCIDR(strings.TrimSpace(config.Address)); err != nil {
		return fmt.Errorf("interface address must be CIDR")
	}
	if err := f.Client.SetInterfaceConfig(ctx, command); err != nil {
		var applied *tools.InterfaceApplyError
		if errors.As(err, &applied) {
			return agentcommon.ConfigPhaseError(commonproto.ServerConfigFailure_APPLY_INTERFACE, err)
		}
		return err
	}
	if err := f.applyHostNetwork(ctx, HostNetworkConfig{Address: config.Address, MTU: config.MTU, IPv6Address: config.IPv6Address, ReplacedIPv6Address: config.ReplacedIPv6Address, ListenPort: config.ListenPort, ReplacedAddress: config.ReplacedAddress, BlockedCountries: config.BlockedCountries, ProtectInternal: config.ProtectInternal}); err != nil {
		return agentcommon.ConfigPhaseError(commonproto.ServerConfigFailure_APPLY_NETWORK, fmt.Errorf("apply AmneziaWG host network: %w", err))
	}
	if err := f.SnapshotInterface(ctx); err != nil {
		return agentcommon.ConfigPhaseError(commonproto.ServerConfigFailure_SAVE_RUNTIME, fmt.Errorf("persist AmneziaWG interface snapshot: %w", err))
	}
	if err := f.SaveBootConfiguration(ctx); err != nil {
		return agentcommon.ConfigPhaseError(commonproto.ServerConfigFailure_SAVE_BOOT, fmt.Errorf("persist AmneziaWG boot configuration: %w", err))
	}
	return nil
}

type HostNetworkConfig struct {
	MTU                 int
	ReplacedIPv6Address string
	IPv6Address         string
	ProtectInternal     bool
	BlockedCountries    []string
	Address             string
	ListenPort          int
	ReplacedAddress     string
}

func (f *localVPN) applyHostNetwork(ctx context.Context, config HostNetworkConfig) error {
	if config.MTU != 0 {
		if err := f.SetMTU(ctx, config.MTU); err != nil {
			return err
		}
	}
	if err := f.ReplaceAddress(ctx, config.Address); err != nil {
		return err
	}
	if config.IPv6Address != "" {
		if err := f.ReplaceAddress(ctx, config.IPv6Address); err != nil {
			return err
		}
	}
	if !f.BootConfigEnabled() {
		if len(config.BlockedCountries) > 0 || config.ProtectInternal {
			return fmt.Errorf("boot config path is required for GeoIP")
		}
		return nil
	}
	host, err := f.ReadBootConfiguration()
	if err != nil {
		return err
	}
	rules, err := f.NetworkRules(config.Address, config.ListenPort)
	if err != nil {
		return err
	}
	if config.IPv6Address != "" {
		if err := f.AddIPv6Network(&rules, config.IPv6Address, config.ListenPort); err != nil {
			return err
		}
	}
	if err := f.InstallNetworkRules(ctx, rules); err != nil {
		return err
	}
	for _, old := range append(strings.Split(host.Address, ","), config.ReplacedAddress, config.ReplacedIPv6Address) {
		old = strings.TrimSpace(old)
		if old == "" || old == config.Address || old == config.IPv6Address {
			continue
		}
		if err := f.RemoveAddress(ctx, old); err != nil {
			return err
		}
	}
	if err := f.applyFirewall(ctx, config.BlockedCountries, config.ProtectInternal, false); err != nil {
		return err
	}
	addresses := config.Address
	if config.IPv6Address != "" {
		addresses += ", " + config.IPv6Address
	}
	if err := f.WriteBootNetwork(host, addresses, config.MTU, rules); err != nil {
		return err
	}
	return f.PruneNetworkRules(ctx, rules)
}
