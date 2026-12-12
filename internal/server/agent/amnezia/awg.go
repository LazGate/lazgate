package amnezia

import (
	"context"
	"errors"
	"laz/internal/common/diagnostics"
	agentoperations "laz/internal/server/agent/operations"
	"net/netip"
	"regexp"
	"strings"
	"time"

	yaml "gopkg.in/yaml.v3"

	"laz/internal/common/util"
	nativeawg "laz/internal/server/agent/amnezia/config"
	"laz/internal/server/agent/amnezia/native"
	amneziasettings "laz/internal/server/agent/amnezia/settings"
	agentprovisioning "laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
)

const awgAdmin = "lazgate-amnezia-agent"

const AWGApplySettingsStep = "awg.install.apply_settings"

var AWGSteps = []string{"awg.install.prepare", "awg.install.launch", "awg.install.poll", "awg.install.ufw_rules", "awg.install.handoff", "awg.install.register", "awg.install.agent", "awg.install.verify", "awg.install.wait_agent", AWGApplySettingsStep, "awg.install.done", "awg.install.addresses", "awg.install.dns", "awg.install.dns_wait"}

type AWGRequest struct {
	OutgoingIPv6        agentprovisioning.OutgoingIPv6Mode `json:"outgoing_ipv6"`
	DDNS                *ddns.Installation                 `json:"ddns,omitempty"`
	Settings            *amneziasettings.Input             `json:"settings,omitempty"`
	EnableUFW           bool                               `json:"enable_ufw,omitempty"`
	AllowPackageUpgrade *bool                              `json:"allow_package_upgrade"`
	SSHHost             string                             `json:"ssh_host"`
	SSHPort             int                                `json:"ssh_port"`
	BootstrapUser       string                             `json:"bootstrap_user"`
	BootstrapPassword   string                             `json:"bootstrap_password"`
	NodeName            string                             `json:"node_name"`
	Region              string                             `json:"region"`
	EndpointHost        string                             `json:"endpoint_host"`
	ListenPort          int                                `json:"listen_port"`
	Subnet              string                             `json:"subnet"`
}

// AWGInstallInput deliberately cannot hold the initial SSH credentials.
type AWGInstallInput struct {
	EnableUFW        bool                               `json:"enable_ufw,omitempty"`
	OutgoingIPv6     agentprovisioning.OutgoingIPv6Mode `json:"outgoing_ipv6"`
	DDNS             *ddns.Installation                 `json:"ddns,omitempty"`
	Settings         *amneziasettings.Input             `json:"settings,omitempty"`
	SSHHost          string                             `json:"ssh_host"`
	SSHPort          int                                `json:"ssh_port"`
	NodeName         string                             `json:"node_name"`
	Region           string                             `json:"region"`
	EndpointHost     string                             `json:"endpoint_host"`
	ListenPort       int                                `json:"listen_port"`
	Subnet           string                             `json:"subnet"`
	InterfaceName    string                             `json:"interface_name"`
	InstallerVersion string                             `json:"installer_version"`
}

// AWGState is carried only in the encrypted persistent outbox, never in API responses.
type AWGState struct {
	InputEdited          bool                      `json:"input_edited,omitempty"`
	Replaces             util.UUID                 `json:"replaces,omitempty"`
	InitialConfiguration bool                      `json:"initial_configuration,omitempty"`
	DDNSSelection        *ddns.Installation        `json:"ddns_selection,omitempty"`
	OutgoingIPv6Enabled  *bool                     `json:"outgoing_ipv6_enabled,omitempty"`
	EventPrincipal       util.UUID                 `json:"event_principal"`
	Input                AWGInstallInput           `json:"input"`
	Identity             InstallationIdentity      `json:"identity"`
	Config               model.AmneziaWGNodeConfig `json:"config"`
	ServerURL            string                    `json:"server_url"`
	AgentTarget          string                    `json:"agent_target"`
	DownloadBase         string                    `json:"download_base"`
	BootID               string                    `json:"boot_id"`
	Runs                 int                       `json:"runs"`
	Deadline             time.Time                 `json:"deadline"`
}

type AWGStepResult struct {
	State AWGState
	Next  string
	Wait  time.Duration
	Done  bool
}

type awgStore interface {
	GetNode(util.UUID) (model.Node, error)
	CreateAmneziaWGNodeConfig(model.AmneziaWGNodeConfig) (model.AmneziaWGNodeConfig, error)
	GetAmneziaWGNodeConfig(util.UUID) (model.AmneziaWGNodeConfig, error)
}

func (i *Installer) BootstrapAWG(ctx context.Context, in AWGRequest, serverURL string, target string, downloads string) (AWGState, error) {
	state, err := i.initialAWGState(ctx, in, serverURL, target, downloads)
	if err != nil {
		return state, err
	}
	return state, i.bootstrapAccess(ctx, state, agentprovisioning.SSHConfig{Trust: i.store, Host: state.Input.SSHHost, Port: state.Input.SSHPort, User: in.BootstrapUser, Password: in.BootstrapPassword})
}

func (i *Installer) initialAWGState(ctx context.Context, in AWGRequest, serverURL, target, downloads string) (AWGState, error) {
	if err := in.OutgoingIPv6.Validate(); err != nil {
		return AWGState{}, err
	}
	if err := agentprovisioning.ValidateAgentServerTrustMaterial(i.agentServerCertPEM); err != nil {
		return AWGState{}, err
	}
	if _, ok := i.store.(awgStore); !ok {
		return AWGState{}, errors.New("AWG storage is unavailable")
	}
	var metadataErr error
	in.SSHHost, metadataErr = agentprovisioning.NormalizeServerIP(in.SSHHost)
	if metadataErr != nil {
		return AWGState{}, metadataErr
	}
	in.Region, metadataErr = agentprovisioning.NormalizeServerRegion(in.Region)
	if metadataErr != nil {
		return AWGState{}, metadataErr
	}
	if in.SSHPort == 0 {
		in.SSHPort = 22
	}
	if in.BootstrapUser == "" {
		in.BootstrapUser = "root"
	}
	if in.ListenPort == 0 {
		in.ListenPort = 51820
	}
	if in.Subnet == "" {
		in.Subnet = "10.8.1.0/24"
	}
	if in.EndpointHost == "" {
		in.EndpointHost = in.SSHHost
	}
	if in.Settings != nil {
		settings := *in.Settings
		settings.Version = 0
		if settings.EndpointHost == "" {
			settings.EndpointHost = in.SSHHost
		}
		key, err := nativeawg.GeneratePresharedKey()
		if err != nil {
			return AWGState{}, err
		}
		preview, err := settings.Apply(model.AmneziaWGNodeConfig{ServerPrivateKey: "installer-generated", ServerPublicKey: "installer-generated", HeaderProtectionKey: key})
		if err != nil {
			return AWGState{}, err
		}
		in.EndpointHost, in.ListenPort, in.Subnet = preview.EndpointHost, preview.ListenPort, preview.ClientIPv4CIDR
		in.Settings = &settings
	}
	if !validAWGHost(in.EndpointHost) || !regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`).MatchString(in.BootstrapUser) {
		return AWGState{}, errors.New("invalid SSH host, endpoint host or bootstrap user")
	}
	if err := model.ValidateName("node_name", in.NodeName); err != nil {
		return AWGState{}, err
	}
	if len(in.NodeName) > 128 {
		return AWGState{}, errors.New("invalid node name")
	}
	if _, err := native.ParseSubnet(in.Subnet); err != nil {
		return AWGState{}, err
	}
	if in.ListenPort < 1 || in.ListenPort > 65535 || in.SSHPort < 1 || in.SSHPort > 65535 || in.SSHHost == "" || in.NodeName == "" || in.BootstrapPassword == "" {
		return AWGState{}, errors.New("valid SSH host, ports, password and node name are required")
	}
	if strings.ContainsAny(in.EndpointHost, "\r\n\x00 /'\"") {
		return AWGState{}, errors.New("invalid endpoint host")
	}
	if !strings.HasPrefix(downloads, "https://") {
		return AWGState{}, errors.New("agent download base must use HTTPS")
	}
	private, public, err := agentprovisioning.GenerateSSHKey()
	if err != nil {
		return AWGState{}, err
	}
	id := util.New()
	certs, err := agentprovisioning.GenerateMTLSFiles(id)
	if err != nil {
		return AWGState{}, err
	}
	input := AWGInstallInput{EnableUFW: in.EnableUFW, SSHHost: in.SSHHost, SSHPort: in.SSHPort, NodeName: in.NodeName, Region: in.Region, EndpointHost: in.EndpointHost, ListenPort: in.ListenPort, Subnet: in.Subnet, InterfaceName: "awg0", InstallerVersion: native.AWGInstallerVersion}
	input.Settings = in.Settings
	input.OutgoingIPv6 = in.OutgoingIPv6
	input.DDNS = in.DDNS
	nodeID := util.New()
	if snapshot := agentprovisioning.AcceptedSnapshot(ctx); snapshot != nil && !snapshot.NodeID.IsZero() {
		nodeID = snapshot.NodeID
	}
	state := AWGState{Input: input, ServerURL: serverURL, AgentTarget: target, DownloadBase: downloads, Deadline: time.Now().UTC().Add(agentoperations.AWGOperationLifetime), Identity: InstallationIdentity{NodeID: nodeID, NodeInstanceID: util.New(), InstallationID: id, AgentType: "amneziawg", PrivateKey: private, PublicKey: public, CAPEM: certs.CAPEM, NodeCertPEM: certs.NodeCertPEM, NodeKeyPEM: certs.NodeKeyPEM}}
	c := model.AmneziaWGNodeConfig{NodeID: state.Identity.NodeID, EndpointHost: in.EndpointHost, EndpointPort: in.ListenPort, ListenPort: in.ListenPort, ClientIPv4CIDR: in.Subnet, DNS: nativeawg.DefaultDNS, MTU: nativeawg.DefaultMTU, JC: 4, JMin: 40, JMax: 70, S1: 15, S2: 15, S3: 12, S4: 12, H1: "1", H2: "2", H3: "3", H4: "4", ContentPaddingAddition: "32-128", ConfigVersionMS: time.Now().UnixMilli()}
	pool, err := native.ParseSubnet(in.Subnet)
	if err != nil {
		return state, err
	}
	c.ServerIPv4 = pool.Server.String()
	c.FirstClientIPv4 = pool.First.String()
	c.LastClientIPv4 = pool.Last.String()
	c.ServerPrivateKey, c.ServerPublicKey, err = nativeawg.GenerateKeyPair()
	if err != nil {
		return state, err
	}
	c.HeaderProtectionKey, err = nativeawg.GeneratePresharedKey()
	if err != nil {
		return state, err
	}
	if in.Settings != nil {
		c, err = in.Settings.Apply(c)
	}
	if err != nil {
		return state, err
	}
	state.Config = c
	state.InitialConfiguration = true
	return state, nil
}

// Bootstrap credentials are retained only in the encrypted installation job.
func validAWGHost(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == ""
	}
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if !regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`).MatchString(label) {
			return false
		}
	}
	return true
}

func (i *Installer) ExecuteAWGStep(ctx context.Context, step string, s AWGState) (AWGStepResult, error) {
	if agentprovisioning.IsContinuation(ctx) || !s.Replaces.IsZero() {
		if err := i.refreshInstallation(&s); err != nil {
			return AWGStepResult{State: s}, err
		}
	}
	result := AWGStepResult{State: s}
	client := i.nativeClient(s)
	defer client.Close()
	if time.Now().After(s.Deadline) {
		return result, &InstallError{Code: "REBOOT_TIMEOUT", detail: "provisioning deadline exceeded"}
	}
	var err error
	if (step == "awg.install.ufw_rules" || step == "awg.install.handoff") && s.OutgoingIPv6Enabled == nil {
		var enabled bool
		enabled, err = agentprovisioning.DetectOutgoingIPv6(ctx, s.Input.OutgoingIPv6, client.NetworkInventory)
		if err != nil {
			return result, err
		}
		s.OutgoingIPv6Enabled = &enabled
	}
	switch step {
	case "awg.install.addresses":
		if s.DDNSSelection == nil && s.Input.DDNS != nil {
			v := *s.Input.DDNS
			s.DDNSSelection = &v
		}
		err = agentprovisioning.ResolveDDNSAddresses(ctx, s.Input.DDNS, client.NetworkInventory)
		result.Next = "awg.install.dns"
	case "awg.install.dns":
		if agentprovisioning.NeedsDDNSResolution(s.Input.DDNS) {
			err = agentprovisioning.ResolveDDNSAddresses(ctx, s.Input.DDNS, client.NetworkInventory)
			if err != nil {
				break
			}
		}
		st, ok := i.store.(ddns.Store)
		if !ok {
			err = errors.New("DDNS: хранилище адресов недоступно")
		} else {
			err = ddns.New(st).Publish(ctx, s.Identity.NodeID, s.Input.DDNS)
		}
		result.Next = "awg.install.prepare"
	case "awg.install.dns_wait":
		err = ddns.WaitDNS(ctx, s.Input.EndpointHost, s.Input.DDNS)
		result.Next = "awg.install.done"
	case "awg.install.prepare":
		if s.Input.InstallerVersion == native.AWGInstallerVersion && agentprovisioning.HasStages(ctx) {
			err = client.ProvisionStages(ctx, interfaceSetup(s))
			result.Next = "awg.install.ufw_rules"
			break
		}
		var out string
		out, err = client.Prepare(ctx)
		if err == nil {
			s.BootID = out
		}
		result.Next = "awg.install.launch"
	case "awg.install.launch":
		if s.Runs >= 4 {
			return result, &InstallError{Code: "INSTALLER_FAILED", detail: "installer resume limit exceeded"}
		}
		err = client.Launch(ctx, interfaceSetup(s))
		if err == nil {
			s.Runs++
		}
		result.Next = "awg.install.poll"
		result.Wait = 10 * time.Second
	case "awg.install.poll":
		var status native.InstallerStatus
		status, err = client.Poll(ctx)
		if err != nil {
			if !retryableSSH(err) {
				break
			}
			result.Next = step
			result.Wait = 10 * time.Second
			err = nil
			break
		}

		switch {
		case status.State == native.InstallerComplete:
			result.Next = "awg.install.ufw_rules"
		case status.BootID != s.BootID && (status.RebootStage || (s.Input.InstallerVersion == native.AWGInstallerVersion || s.Input.InstallerVersion == "lazgate-native-1")):
			s.BootID = status.BootID
			result.Next = "awg.install.launch"
		case status.State == native.InstallerPending:
			result.Next = step
			result.Wait = 10 * time.Second
		default:
			err = status.Failure()
		}
	case "awg.install.ufw_rules":
		if err = i.prepareInstallUFW(ctx, s, client.FirewallCommand); err != nil {
			break
		}
		result.Next = "awg.install.handoff"
	case "awg.install.handoff":
		var document native.ConfigurationDocument
		document, err = handoff(ctx, client, interfaceSetup(s))
		if err == nil {
			if s.InitialConfiguration {
				err = document.VerifyInitial(s.Config)
			} else {
				s.Config, err = importAWGConfig(document, s.Input)
			}
			s.Config.OutgoingIPv6 = *s.OutgoingIPv6Enabled
			if err == nil && s.Input.Settings != nil {
				if s.Config.OutgoingIPv6 {
					if s.Input.Settings.IPv6Mode == "" {
						s.Input.Settings.IPv6Mode = "all"
					}
				} else {
					s.Input.Settings.IPv6Mode = "off"
					s.Input.Settings.IPv6Networks = ""
				}
				s.Config, err = s.Input.Settings.Apply(s.Config)
			}
			if s.Config.OutgoingIPv6 && s.Input.Settings == nil {
				s.Config.ClientRouteAllowedIPs = "0.0.0.0/0, ::/0"
			}
			s.Config.NodeID = s.Identity.NodeID
		} else {
			var malformed *native.ConfigurationDecodeError
			if errors.As(err, &malformed) {
				// A malformed document invalidates the imported config; command failures retain it.
				s.Config = model.AmneziaWGNodeConfig{NodeID: s.Identity.NodeID}
			}
		}
		result.Next = "awg.install.register"
	case "awg.install.register":
		s, err = i.registerAWG(s)
		result.Next = "awg.install.agent"
	case "awg.install.agent":
		var input agentprovisioning.AgentInstallScriptInput
		input, err = agentSetup(s, i.agentServerCertPEM, i.store)
		if err == nil {
			err = client.InstallAgent(ctx, input)
		}
		result.Next = "awg.install.verify"
	case "awg.install.verify":
		err = client.Verify(ctx, interfaceSetup(s))
		result.Next = "awg.install.wait_agent"
	case "awg.install.wait_agent":
		runtime, e := i.store.GetNodeRuntime(s.Identity.InstallationID)
		if e != nil || runtime.AgentStatus != "online" || runtime.ServiceStatus != "active" || runtime.LastHeartbeatAt.IsZero() || time.Since(runtime.LastHeartbeatAt) > 90*time.Second {
			result.Next = step
			result.Wait = 5 * time.Second
		} else {
			result.Next = awgCompletionStep(s)
			if s.Input.Settings != nil || s.Config.OutgoingIPv6 {
				result.Next = AWGApplySettingsStep
			}
		}
	case "awg.install.done":
		if s.Input.EnableUFW {
			err = agentprovisioning.VerifyInstallationPaths(ctx, client.FirewallCommand, "amnezia", s.Input.EndpointHost, s.Replaces.IsZero())
		}
		result.Done = err == nil
	default:
		err = errors.New("unknown AWG provisioning step")
	}
	result.State = s
	if retryableSSH(err) {
		result.Next = step
		result.Wait = 10 * time.Second
		return result, nil
	}
	// Remote diagnostics may contain generated key material. Never persist raw output.
	if err != nil {
		if strings.HasPrefix(err.Error(), "DDNS:") {
			return result, err
		}
		return result, &InstallError{Code: awgFailureCode(step, err), detail: diagnostics.Text(err.Error(), s.Identity.PrivateKey, s.Identity.NodeKeyPEM, s.Config.ServerPrivateKey, s.Config.HeaderProtectionKey)}
	}
	return result, nil
}

func awgFailureCode(step string, err error) InstallFailureCode {
	if errors.Is(err, agentprovisioning.ErrSSHTrust) {
		return "SSH_HOST_KEY_UNTRUSTED"
	}
	if code := native.FailureCode(err); code != "" {
		return InstallFailureCode(code)
	}
	switch step {
	case "awg.install.prepare":
		return "INSTALLER_FAILED"
	case "awg.install.agent":
		return "AGENT_INSTALL_FAILED"
	case "awg.install.verify", "awg.install.handoff":
		return "AWG_INTERFACE_FAILED"
	case "awg.install.wait_agent":
		return "AGENT_CONNECTION_FAILED"
	default:
		return "INSTALLER_FAILED"
	}
}

func importAWGConfig(document native.ConfigurationDocument, in AWGInstallInput) (model.AmneziaWGNodeConfig, error) {
	identity := document.Identity(nativeawg.DefaultMTU)
	pool, err := native.ParseSubnet(in.Subnet)
	if err != nil {
		return model.AmneziaWGNodeConfig{}, err
	}
	c := model.AmneziaWGNodeConfig{EndpointHost: in.EndpointHost, EndpointPort: in.ListenPort, ListenPort: in.ListenPort, ServerIPv4: pool.Server.String(), ClientIPv4CIDR: in.Subnet, FirstClientIPv4: pool.First.String(), LastClientIPv4: pool.Last.String(), ServerPrivateKey: identity.PrivateKey, HeaderProtectionKey: identity.HeaderProtectionKey, DNS: nativeawg.DefaultDNS, MTU: nativeawg.DefaultMTU, ConfigVersionMS: time.Now().UnixMilli()}
	c.ContentPaddingAddition = identity.ContentPaddingAddition
	if !document.Matches(netip.PrefixFrom(pool.Server, pool.Network.Bits()).String(), in.ListenPort) {
		return c, errors.New("installer interface address/port mismatch")
	}
	c.MTU = identity.MTU
	if !document.CPSDisabled() {
		return c, errors.New("CPS must be disabled")
	}
	c.ServerPublicKey, err = nativeawg.PublicKeyFromPrivate(c.ServerPrivateKey)
	if err != nil {
		return c, err
	}
	parameters, err := document.Parameters()
	c.H1, c.H2, c.H3, c.H4 = parameters.H1, parameters.H2, parameters.H3, parameters.H4
	c.JC, c.JMin, c.JMax = parameters.JC, parameters.JMin, parameters.JMax
	c.S1, c.S2, c.S3, c.S4 = parameters.S1, parameters.S2, parameters.S3, parameters.S4
	if err != nil {
		return c, err
	}
	if c.HeaderProtectionKey == "" {
		return c, errors.New("AWG 3.1 key missing")
	}
	return c, nativeawg.ValidateNodeConfig(c)
}

func (i *Installer) registerAWG(s AWGState) (AWGState, error) {
	st := i.store.(awgStore)
	cert, err := agentprovisioning.ParseMTLSCertificate(s.Identity.NodeCertPEM)
	if err != nil {
		return s, err
	}
	node, _, _, err := agentprovisioning.EnsureRegistration(i.store, model.Node{ID: s.Identity.NodeID, Name: s.Input.NodeName, Region: s.Input.Region, Type: model.NodeTypeNativeAmneziaWG}, model.NodeInstance{ID: s.Identity.NodeInstanceID, NodeID: s.Identity.NodeID, Host: s.Input.SSHHost, SSHPort: s.Input.SSHPort, SSHUser: awgAdmin, SSHKey: s.Identity.PrivateKey}, model.AgentInstallation{ID: s.Identity.InstallationID, NodeInstanceID: s.Identity.NodeInstanceID, AgentType: "amneziawg", CertificateFingerprintSHA256: agentprovisioning.CertificateFingerprint(cert), CertificateSerial: cert.SerialNumber.String(), CertificateNotBefore: cert.NotBefore, CertificateNotAfter: cert.NotAfter}, s.Replaces)
	if err != nil {
		return s, err
	}
	s.Identity.Node = node
	if _, err = st.GetAmneziaWGNodeConfig(node.ID); err != nil {
		s.Config, err = st.CreateAmneziaWGNodeConfig(s.Config)
	}
	if err == nil {
		binding := s.DDNSSelection
		if binding == nil {
			binding = s.Input.DDNS
		}
		err = agentprovisioning.SaveNetworkPreferences(context.Background(), i.store, node.ID, s.Input.OutgoingIPv6, binding)
	}
	return s, err
}

type InstallStore interface {
	agentprovisioning.SSHTrustStore
	agentprovisioning.RegistrationStore
	GetNodeRuntime(util.UUID) (model.NodeRuntime, error)
}
type Installer struct {
	store              InstallStore
	agentServerCertPEM string
	awgExecute         func(context.Context, AWGState, string) (string, error)
}

func NewInstaller(st InstallStore) *Installer         { return &Installer{store: st} }
func (i *Installer) SetAgentServerCertPEM(pem string) { i.agentServerCertPEM = strings.TrimSpace(pem) }

type InstallationIdentity struct {
	NodeID         util.UUID  `json:"node_id"`
	NodeInstanceID util.UUID  `json:"node_instance_id"`
	InstallationID util.UUID  `json:"installation_id"`
	AgentType      string     `json:"agent_type"`
	PrivateKey     string     `json:"private_key"`
	PublicKey      string     `json:"public_key"`
	CAPEM          string     `json:"ca_pem"`
	NodeCertPEM    string     `json:"node_cert_pem"`
	NodeKeyPEM     string     `json:"node_key_pem"`
	Node           model.Node `json:"node"`
}

func (i *Installer) nativeClient(s AWGState) *native.Client {
	options := native.Options{SSH: agentprovisioning.SSHConfig{Trust: i.store, Host: s.Input.SSHHost, Port: s.Input.SSHPort, User: awgAdmin, PrivateKey: s.Identity.PrivateKey}}
	access, err := agentprovisioning.CurrentInstallationAccess(i.store, s.Identity.NodeID, s.Identity.NodeInstanceID, s.Identity.InstallationID, options.SSH, s.Replaces)
	if err != nil {
		options.Execute = func(context.Context, string) (string, error) { return "", err }
		return native.New(options)
	}
	options.SSH = access
	if i.awgExecute != nil {
		options.Execute = func(ctx context.Context, script string) (string, error) { return i.awgExecute(ctx, s, script) }
	}
	return native.New(options)
}

func interfaceSetup(s AWGState) native.InterfaceOptions {
	options := native.InterfaceOptions{NodeName: s.Input.NodeName, ListenPort: s.Input.ListenPort, Subnet: s.Input.Subnet}
	if s.InitialConfiguration {
		options.Configuration = &s.Config
	}
	return options
}
func accessSetup(s AWGState) native.AccessOptions {
	return native.AccessOptions{InterfaceOptions: interfaceSetup(s), PublicKey: s.Identity.PublicKey, InstallationID: s.Identity.InstallationID}
}
func agentSetup(s AWGState, serverCA string, source any) (agentprovisioning.AgentInstallScriptInput, error) {
	config := map[string]any{
		"node_id": s.Identity.NodeID, "installation_id": s.Identity.InstallationID, "agent_type": "amneziawg",
		"server_url": s.ServerURL, "agent_grpc_target": s.AgentTarget,
		"state_path": "/var/lib/lazgate-amnezia-agent/state.db", "transport_path": "/var/lib/lazgate-amnezia-agent/transport.db",
		"mtls":      map[string]string{"ca_file": "/etc/lazgate-amnezia-agent/server-ca.crt", "cert_file": "/etc/lazgate-amnezia-agent/node.crt", "key_file": "/etc/lazgate-amnezia-agent/node.key"},
		"amneziawg": map[string]any{"interface_name": "awg0", "config_path": "/var/lib/lazgate-amnezia-agent/awg/awg0.conf", "use_sudo": true},
		"sync":      map[string]int{"auth_sync_interval_seconds": 30, "reconnect_min_backoff_seconds": 1, "reconnect_max_backoff_seconds": 300},
	}
	raw, err := yaml.Marshal(config)
	if err != nil {
		return agentprovisioning.AgentInstallScriptInput{}, err
	}
	settings, err := agentprovisioning.PrepareAgentSettings(source, s.Identity.InstallationID)
	if err != nil {
		return agentprovisioning.AgentInstallScriptInput{}, err
	}
	initial, err := agentprovisioning.WithAgentSettings(string(raw), settings)
	if err != nil {
		return agentprovisioning.AgentInstallScriptInput{}, err
	}
	return agentprovisioning.AgentInstallScriptInput{AgentDownloadBase: s.DownloadBase, AgentConfig: initial, CAPEM: s.Identity.CAPEM, NodeCertPEM: s.Identity.NodeCertPEM, NodeKeyPEM: s.Identity.NodeKeyPEM, ServerCAPEM: serverCA}, nil
}

func (i *Installer) CancelAWGInstallation(ctx context.Context, s AWGState) (bool, error) {
	client := i.nativeClient(s)
	defer client.Close()
	running, err := client.CancelStages(ctx)
	if err != nil || running {
		return running, err
	}
	return client.InstallerRunning(agentprovisioning.CancellationContext(ctx))
}

func (i *Installer) CancelDNS(ctx context.Context, state AWGState) error {
	if st, ok := i.store.(ddns.Store); ok {
		return ddns.New(st).Cancel(ctx, state.Identity.NodeID, state.Input.DDNS)
	}
	return nil
}
