package shoes

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/domainname"
	"laz/internal/common/firewall"
	"laz/internal/common/hostfirewall"
	"net"

	"strings"
	"time"

	"laz/internal/common/diagnostics"
	"laz/internal/common/managedweb"

	"laz/internal/common/hostlock"
	"laz/internal/common/protocol"
	shoesconfig "laz/internal/common/protocol/shoes/config"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	common "laz/internal/server/agent/common"
	"laz/internal/server/agent/linuxsettings"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"

	"gopkg.in/yaml.v3"
)

var InstallSteps = []string{"shoes.install.addresses", "shoes.install.dns", "shoes.install.binary", "shoes.install.dns_wait", "shoes.install.ufw_rules", "shoes.install.config", "shoes.install.register", "shoes.install.agent", "shoes.install.start", "shoes.install.wait_agent", "shoes.install.certificate", "shoes.install.verify", "shoes.install.linux"}

type InstallStore interface {
	GetActiveAgentInstallation(util.UUID) (model.AgentInstallation, error)
	provisioning.SSHTrustStore
	ddns.Store
	provisioning.RegistrationStore
	SettingsStore
	CreateHysteria2NodeConfig(model.Hysteria2NodeConfig) (model.Hysteria2NodeConfig, error)
	GetNodeRuntime(util.UUID) (model.NodeRuntime, error)
	GetActiveNodeInstance(util.UUID) (model.NodeInstance, error)
}

type Installer struct {
	ReleaseBase          string
	Hub                  *Hub
	ConfirmConfiguration func(context.Context, util.UUID, util.UUID) error
	store                InstallStore
	serverCertificate    string
}

func NewInstaller(st InstallStore) *Installer           { return &Installer{store: st, ReleaseBase: ReleaseURL} }
func (i *Installer) SetAgentServerCertPEM(value string) { i.serverCertificate = value }

type InstallRequest struct {
	Linux               *linuxsettings.Plan           `json:"linux,omitempty"`
	EnableUFW           bool                          `json:"enable_ufw,omitempty"`
	AllowPackageUpgrade *bool                         `json:"allow_package_upgrade"`
	NodeName            string                        `json:"node_name"`
	Region              string                        `json:"region"`
	SSHHost             string                        `json:"ssh_host"`
	SSHPort             int                           `json:"ssh_port"`
	BootstrapUser       string                        `json:"bootstrap_user"`
	BootstrapPassword   string                        `json:"bootstrap_password,omitempty"`
	PublicDomain        string                        `json:"public_domain"`
	OutgoingIPv6        provisioning.OutgoingIPv6Mode `json:"outgoing_ipv6"`
	DDNS                *ddns.Installation            `json:"ddns,omitempty"`
	Settings            shoesconfig.Settings          `json:"settings"`
}

func (r InstallRequest) InstallationDomain() string {
	if name := strings.TrimSpace(r.PublicDomain); name != "" {
		return name
	}
	if ip := net.ParseIP(strings.TrimSpace(r.SSHHost)); ip.To4() != nil {
		return "sh2." + strings.ReplaceAll(ip.String(), ".", "-") + ".sslip.io"
	}
	return ""
}

func (r *InstallRequest) Validate() error {
	var err error
	r.NodeName = strings.TrimSpace(r.NodeName)
	if err = model.ValidateName("name", r.NodeName); err != nil {
		return err
	}
	if r.SSHHost, err = provisioning.NormalizeServerIP(r.SSHHost); err != nil {
		return err
	}
	if r.Region, err = provisioning.NormalizeServerRegion(r.Region); err != nil {
		return err
	}
	if r.SSHPort == 0 {
		r.SSHPort = 22
	}
	if r.BootstrapUser == "" {
		r.BootstrapUser = "root"
	}
	if r.SSHPort < 1 || r.SSHPort > 65535 || strings.TrimSpace(r.BootstrapPassword) == "" {
		return errors.New("SSH port and bootstrap password are required")
	}
	r.PublicDomain = r.InstallationDomain()
	if r.PublicDomain == "" {
		return errors.New("public domain is required for IPv6 SSH")
	}
	r.PublicDomain, err = domainname.Domain(r.PublicDomain)
	if err != nil {
		return err
	}
	if !util.PublicDomain(r.PublicDomain) || r.Settings.Staging || r.Settings.LocalHTTP != "" {
		return errors.New("invalid Shoes public address or installation settings")
	}
	if r.OutgoingIPv6 == "" {
		r.OutgoingIPv6 = provisioning.IPv6Auto
	}
	if r.OutgoingIPv6 != provisioning.IPv6Auto && r.OutgoingIPv6 != provisioning.IPv6On && r.OutgoingIPv6 != provisioning.IPv6Off {
		return errors.New("invalid outgoing IPv6 mode")
	}
	if p := r.Linux; p != nil && (!p.Confirmed || p.Disable || p.Interface == "" || len(p.Snapshot) == 0 || len(p.Snapshot) > 65536 || len(p.Changes) == 0) {
		return errors.New("Invalid network plan")
	}
	return r.Settings.Validate()
}

type InstallCommand struct {
	Request                                       InstallRequest
	ServerURL, AgentGRPCTarget, AgentDownloadBase string
}
type installState struct {
	InputEdited       bool                   `json:"input_edited,omitempty"`
	Replaces          util.UUID              `json:"replaces,omitempty"`
	OperationID       util.UUID              `json:"operation_id"`
	NodeID            util.UUID              `json:"node_id"`
	InstanceID        util.UUID              `json:"instance_id"`
	InstallationID    util.UUID              `json:"installation_id"`
	Input             InstallRequest         `json:"input"`
	DDNSSelection     *ddns.Installation     `json:"ddns_selection,omitempty"`
	SSHKey            string                 `json:"ssh_key"`
	MTLS              provisioning.MTLSFiles `json:"mtls"`
	Deadline          int64                  `json:"deadline_ms,omitempty"`
	ReleaseBase       string                 `json:"release_base"`
	SharedWeb         bool                   `json:"shared_web"`
	BindIPv6          bool                   `json:"bind_ipv6"`
	OutgoingIPv6      bool                   `json:"outgoing_ipv6"`
	ServerURL         string                 `json:"server_url"`
	AgentGRPCTarget   string                 `json:"agent_grpc_target"`
	AgentDownloadBase string                 `json:"agent_download_base"`
}

func (i *Installer) StartInstall(ctx context.Context, journal operations.OperationJournal, op operations.Operation, c InstallCommand, publish func(context.Context, model.Event) model.Event) {
	state, err := i.initialState(op.ID, c)
	if err == nil {
		access := provisioning.SSHConfig{Host: state.Input.SSHHost, Port: state.Input.SSHPort, User: state.Input.BootstrapUser, Password: state.Input.BootstrapPassword}
		state.Input.BootstrapPassword = ""
		err = operations.EnqueueBootstrap(ctx, journal, op, state.NodeID, "shoes", state, access, c.Request.AllowPackageUpgrade != nil && *c.Request.AllowPackageUpgrade)
	}
	if err != nil {
		operations.StartBootstrap(ctx, journal, op, func(context.Context) (util.UUID, *queue.Message, error) { return util.UUID{}, nil, err }, publish)
	}
}

func (i *Installer) initialState(op util.UUID, c InstallCommand) (installState, error) {
	if err := ValidateSource(i.ReleaseBase); err != nil {
		return installState{}, err
	}
	s := installState{ReleaseBase: i.ReleaseBase, OperationID: op, NodeID: util.New(), InstanceID: util.New(), InstallationID: util.New(), Input: c.Request, ServerURL: c.ServerURL, AgentGRPCTarget: c.AgentGRPCTarget, AgentDownloadBase: c.AgentDownloadBase}
	if err := s.Input.Validate(); err != nil {
		return s, err
	}
	if err := provisioning.ValidateAgentServerTrustMaterial(i.serverCertificate); err != nil {
		return s, err
	}
	var err error
	s.SSHKey, _, err = provisioning.GenerateSSHKey()
	if err != nil {
		return s, err
	}
	s.MTLS, err = provisioning.GenerateMTLSFiles(s.InstallationID)
	if err != nil {
		return s, err
	}
	return s, nil
}
func (i *Installer) bootstrapState(ctx context.Context, s installState, access provisioning.SSHConfig) (installState, error) {
	access.Trust = i.store
	conn, err := provisioning.DialSSH(ctx, access)
	if err != nil {
		return s, err
	}
	defer conn.Close()
	run := func(ctx context.Context, script string) (string, error) {
		return provisioning.RunPrivilegedSSH(ctx, conn, script)
	}
	if err = provisioning.PrepareBootstrapAccess(ctx, run); err != nil {
		return s, err
	}
	out, err := run(provisioning.WithActionName(ctx, "Check shared Caddy configuration"), managedweb.ProbeScript)
	if err != nil {
		return s, err
	}
	if s.SharedWeb, err = managedweb.ParseProbe(out); err != nil {
		return s, err
	}
	if s.SharedWeb {
		out, err := run(ctx, localHTTPProbe(s.Input.Settings))
		if err != nil {
			return s, err
		}
		s.Input.Settings.LocalHTTP = strings.TrimSpace(out)
		if err = s.Input.Settings.Validate(); err != nil {
			return s, err
		}
	}
	public, err := provisioning.SSHPublicKey(s.SSHKey)
	if err != nil {
		return s, err
	}
	body, err := provisioning.SSHUserScript(AgentUser, public)
	if err != nil {
		return s, err
	}
	script, err := provisioning.OwnBootstrap(s.InstallationID, AgentUser, ExistingInstallationCheck+portGuard(s.Input.Settings, s.SharedWeb), body)
	if err != nil {
		return s, err
	}
	if _, err = run(provisioning.WithActionName(ctx, "Prepare the management account and SSH key"), script); err != nil {
		return s, err
	}
	err = i.withSSH(ctx, s, func(run runner) error { _, err := run(ctx, "true"); return err })
	return s, err
}

func (i *Installer) HandleBootstrap(ctx context.Context, m queue.Message) (operations.Result, error) {
	var s installState
	ctx, job, err := operations.ReadBootstrap(ctx, m, &s)
	if err != nil {
		return operations.Result{Status: queue.StatusFailed}, err
	}
	s, err = i.bootstrapState(ctx, s, job.Access)
	if err != nil {
		return operations.Result{Status: queue.StatusFailed, PublicReason: diagnostics.Text(err.Error(), job.Access.Password, s.SSHKey)}, nil
	}
	next := s.message(InstallSteps[0])
	next = operations.PrepareInstallSystem(job.OperationID, provisioning.SSHConfig{Host: s.Input.SSHHost, Port: s.Input.SSHPort, User: AgentUser, PrivateKey: s.SSHKey}, job.Upgrade, append(append([]provisioning.Dependency{}, provisioning.BaseDependencies...), Dependencies...), next, job.Plan)
	if s.Input.EnableUFW {
		next.Type = operations.InstallFirewall
	}
	return operations.Result{Status: queue.StatusApplied, Next: []queue.Message{next}}, nil
}

func (s installState) message(step string) queue.Message {
	raw, _ := json.Marshal(s)
	return queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: step, Payload: raw, Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}
}

type runner func(context.Context, string) (string, error)

func (i *Installer) withSSH(ctx context.Context, s installState, fn func(runner) error) error {
	access, err := provisioning.CurrentInstallationAccess(i.store, s.NodeID, s.InstanceID, s.InstallationID, provisioning.SSHConfig{Trust: i.store, Host: s.Input.SSHHost, Port: s.Input.SSHPort, User: AgentUser, PrivateKey: s.SSHKey}, s.Replaces)
	if err != nil {
		return err
	}
	conn, err := provisioning.DialSSH(ctx, access)
	if err != nil {
		return err
	}
	defer conn.Close()
	return fn(func(ctx context.Context, script string) (string, error) {
		return provisioning.RunPrivilegedSSH(ctx, conn, script)
	})
}

func (i *Installer) Handle(ctx context.Context, m queue.Message) (operations.Result, error) {
	var s installState
	if err := json.Unmarshal(m.Payload, &s); err != nil {
		return operations.Result{Status: queue.StatusFailed}, err
	}
	now := time.Now()
	step := m.Type
	wait := time.Duration(0)
	switch step {
	case "shoes.install.linux":
		result := operations.Result{Status: queue.StatusApplied}
		if s.Input.Linux == nil {
			return result, nil
		}
		run := func(ctx context.Context, script string) (string, error) {
			var out string
			e := i.withSSH(ctx, s, func(f runner) error {
				var err error
				out, err = f(ctx, script)
				return err
			})
			return out, e
		}
		receipt, e := linuxsettings.Apply(ctx, run, func(ctx context.Context) error {
			if i.Hub == nil {
				return errors.New("missing agent")
			}
			return common.VerifyManagementExchange(ctx, i.Hub, s.NodeID, s.InstallationID)
		}, s.InstallationID, *s.Input.Linux)
		result.ConfigurationEvidence = map[string]any{"linux_confirmed": e == nil, "linux_warnings": receipt.Warnings}
		if e != nil {
			result.PublicReason = "Network plan rejected or rolled back"
			if errors.Is(e, linuxsettings.ErrUnconfirmed) {
				result.Status = queue.StatusFailed
				result.PublicReason = "Network recovery unconfirmed. Verify the host before retrying."
			}
		} else if len(receipt.Warnings) > 0 {
			result.PublicReason = "Groups rolled back"
		}
		return result, nil
	case "shoes.install.wait_agent":
		state, err := i.store.GetNodeRuntime(s.InstallationID)
		if err != nil || state.AgentStatus != "online" || state.LastHeartbeatAt.IsZero() || time.Since(state.LastHeartbeatAt) > time.Minute {
			wait = 2 * time.Second
		}
	case "shoes.install.certificate":
		if i.Hub == nil {
			return operations.Result{Status: queue.StatusFailed}, errors.New("missing Shoes hub")
		}
		result, e := common.Diagnostic(ctx, i.Hub, s.NodeID, protocol.ShoesHealth)
		if e == nil && result == "failed" {
			return operations.Result{Status: queue.StatusFailed, PublicReason: "Shoes service failed"}, nil
		}
		if e != nil || result != "ready" {
			wait = 15 * time.Second
		} else if web := s.Input.Settings.Web; s.SharedWeb && web != nil && web.Mode == "auto" {
			probe, err := caddyCertificateProbe(s.Input.PublicDomain)
			if err != nil {
				return operations.Result{Status: queue.StatusFailed}, err
			}
			check, cancel := context.WithTimeout(ctx, 10*time.Second)
			err = i.withSSH(provisioning.ObservationContext(check), s, func(run runner) error {
				_, err := run(provisioning.ObservationContext(check), probe)
				return err
			})
			cancel()
			if err != nil {
				wait = 15 * time.Second
			}
		}
	default:
		err := i.execute(ctx, step, &s)
		if result, ok := operations.DNSProviderWait(err); ok {
			return result, err
		}
		if errors.Is(err, ddns.ErrDNSPending) {
			return operations.Result{RetryAt: now.Add(15 * time.Second), PublicReason: err.Error()}, err
		}
		if err != nil {
			if ctx.Err() != nil {
				return operations.Result{RetryAt: now.Add(5 * time.Second)}, ctx.Err()
			}
			return operations.Result{Status: queue.StatusFailed, PublicReason: diagnostics.Text(err.Error(), s.SSHKey, s.Input.Settings.Salamander)}, nil
		}
	}
	if wait > 0 {
		if s.Deadline <= now.UnixMilli() {
			return operations.Result{Status: queue.StatusFailed, PublicReason: "Shoes readiness deadline exceeded"}, nil
		}
		next := s.message(step)
		next.AvailableAt = now.Add(wait)
		return operations.Result{Status: queue.StatusApplied, Next: []queue.Message{next}}, nil
	}
	for n, key := range InstallSteps {
		if key != step {
			continue
		}
		r := operations.Result{Status: queue.StatusApplied}
		if step == "shoes.install.verify" {
			saved, err := i.store.GetHysteria2NodeConfig(s.NodeID)
			if err != nil {
				return operations.Result{Status: queue.StatusFailed}, err
			}
			r.ConfigurationEvidence = map[string]any{"installed": operations.ShoesConfiguration(saved)}
		}
		if n+1 < len(InstallSteps) {
			next := InstallSteps[n+1]
			if next == "shoes.install.linux" && s.Input.Linux == nil {
				return r, nil
			}
			if next == "shoes.install.wait_agent" {
				s.Deadline = time.Now().Add(90 * time.Second).UnixMilli()
			}
			if next == "shoes.install.certificate" {
				s.Deadline = time.Now().Add(15 * time.Minute).UnixMilli()
			}
			r.Next = []queue.Message{s.message(next)}
		}
		return r, nil
	}
	return operations.Result{Status: queue.StatusFailed}, errors.New("unknown Shoes installation step")
}
func (i *Installer) execute(ctx context.Context, step string, s *installState) error {
	switch step {
	case "shoes.install.addresses":
		if s.Input.DDNS != nil {
			copy := *s.Input.DDNS
			s.DDNSSelection = &copy
		}
		return i.withSSH(ctx, *s, func(run runner) error {
			if err := provisioning.ResolveDDNSAddresses(ctx, s.Input.DDNS, run); err != nil {
				return err
			}
			var err error
			s.OutgoingIPv6, err = provisioning.DetectOutgoingIPv6(ctx, s.Input.OutgoingIPv6, run)
			if err != nil {
				return err
			}
			out, err := run(ctx, "if test -f /proc/net/if_inet6 && grep -q . /proc/net/if_inet6; then echo yes; else echo no; fi")
			s.BindIPv6 = strings.TrimSpace(out) == "yes"
			return err
		})
	case "shoes.install.dns":
		if s.Input.DDNS == nil {
			return nil
		}
		if provisioning.NeedsDDNSResolution(s.Input.DDNS) {
			if err := i.withSSH(ctx, *s, func(run runner) error { return provisioning.ResolveDDNSAddresses(ctx, s.Input.DDNS, run) }); err != nil {
				return err
			}
		}
		return ddns.New(i.store).Publish(ctx, s.NodeID, s.Input.DDNS)
	case "shoes.install.binary":
		script, err := binaryScript(s.ReleaseBase)
		if err != nil {
			return err
		}
		return i.withSSH(ctx, *s, func(run runner) error { _, err := run(ctx, script); return err })
	case "shoes.install.dns_wait":
		if s.Input.DDNS == nil {
			return nil
		}
		return ddns.WaitDNS(ctx, s.Input.PublicDomain, s.Input.DDNS)
	case "shoes.install.ufw_rules":
		return i.withSSH(ctx, *s, func(run runner) error {
			if err := hostfirewall.CheckACMEEgress(ctx, provisioning.RunCommand(run)); err != nil {
				return err
			}
			fresh := i.freshFirewallSSH(*s)
			ensure := func(proto firewall.Transport, port int) error {
				if s.SharedWeb && proto == firewall.TCP {
					return provisioning.EnsureShoesCaddyUFW(ctx, provisioning.RunCommand(run), fresh, s.Input.SSHHost, s.InstallationID, port)
				}
				return provisioning.EnsureUFWListener(ctx, provisioning.RunCommand(run), fresh, uninstall.Shoes, s.Input.SSHHost, s.InstallationID, proto, port)
			}
			if err := ensure(firewall.TCP, 80); err != nil {
				return err
			}
			if err := ensure(firewall.UDP, int(s.Input.Settings.Port)); err != nil {
				return err
			}
			w := s.Input.Settings.Web
			if w != nil && w.Mode == "auto" {
				if err := ensure(firewall.TCP, 443); err != nil {
					return err
				}
			}
			if w != nil && w.Mode == "manual" {
				raw, _ := json.Marshal(s.Input.Settings)
				web, err := publicListeners(&model.Hysteria2NodeConfig{SettingsJSON: string(raw)})
				if err != nil {
					return err
				}
				for a := range web {
					if err := provisioning.EnsureBoundUFWListener(ctx, provisioning.RunCommand(run), fresh, uninstall.Shoes, s.InstallationID, a.Addr().String(), firewall.TCP, int(a.Port())); err != nil {
						return err
					}
				}
			}
			if s.SharedWeb {
				route, err := managedweb.ShoesRouteScript(s.Input.PublicDomain, s.Input.Settings.LocalHTTP, w != nil && w.Mode == "auto")
				if err != nil {
					return err
				}
				_, err = run(ctx, hostlock.Script+managedweb.PrepareScript+"\n"+route)
				return err
			}
			return nil
		})
	case "shoes.install.config":
		s.Input.Settings.BindIPv4Only = !s.BindIPv6
		s.Input.Settings.IPv4Only = !s.OutgoingIPv6
		if s.Input.Settings.RequiresGeo() {
			if err := i.withSSH(ctx, *s, func(run runner) error {
				out, e := run(ctx, hostlock.Script+directoryScript+shoesconfig.GeoScript)
				if e != nil {
					return e
				}
				return s.Input.Settings.PinGeo(out)
			}); err != nil {
				return err
			}
		}
		raw, err := s.Input.Settings.Render(s.Input.PublicDomain, shoesconfig.Integration{AuthSocket: "/run/lazgate-shoes-agent/auth.sock", ManagementSocket: "/run/shoes/management.sock"})
		if err != nil {
			return err
		}
		return i.withSSH(ctx, *s, func(run runner) error { _, err := run(ctx, serviceScript(raw)); return err })
	case "shoes.install.register":
		cert, err := provisioning.ParseMTLSCertificate(s.MTLS.NodeCertPEM)
		if err != nil {
			return err
		}
		_, _, _, err = provisioning.EnsureRegistration(i.store, model.Node{ID: s.NodeID, Name: s.Input.NodeName, Region: s.Input.Region, Type: model.NodeTypeNativeShoes}, model.NodeInstance{ID: s.InstanceID, NodeID: s.NodeID, Host: s.Input.SSHHost, SSHPort: s.Input.SSHPort, SSHUser: AgentUser, SSHKey: s.SSHKey}, model.AgentInstallation{ID: s.InstallationID, NodeInstanceID: s.InstanceID, AgentType: "shoes", CertificateFingerprintSHA256: provisioning.CertificateFingerprint(cert), CertificateSerial: cert.SerialNumber.String(), CertificateNotBefore: cert.NotBefore, CertificateNotAfter: cert.NotAfter}, s.Replaces)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(s.Input.Settings)
		if err != nil {
			return err
		}
		v := s.Input.Settings
		c := model.Hysteria2NodeConfig{NodeID: s.NodeID, EndpointHost: s.Input.PublicDomain, EndpointPort: int(v.Port), ObfsEnabled: v.Salamander != "", ObfsPassword: v.Salamander, SettingsJSON: string(raw), UseIPv6: s.OutgoingIPv6}
		if c.ObfsEnabled {
			c.ObfsType = "salamander"
		}
		saved, err := i.store.GetHysteria2NodeConfig(c.NodeID)
		if errors.Is(err, storageerrors.ErrNotFound) {
			saved, err = i.store.CreateHysteria2NodeConfig(c)
		} else if err == nil && (s.InputEdited || !s.Replaces.IsZero()) && (saved.SettingsJSON != c.SettingsJSON || saved.EndpointHost != c.EndpointHost || saved.UseIPv6 != c.UseIPv6) {
			c.ConfigVersionMS = max(saved.ConfigVersionMS+1, time.Now().UnixMilli())
			c.UpdatedAt = time.Now().UTC()
			err = i.store.UpdateHysteria2NodeConfig(c, saved.ConfigVersionMS, nil)
			saved = c
		}
		if err != nil {
			return err
		}
		if saved.EndpointHost != c.EndpointHost || saved.SettingsJSON != c.SettingsJSON {
			return errors.New("Shoes registration conflict")
		}
		return provisioning.SaveNetworkPreferences(ctx, i.store, s.NodeID, s.Input.OutgoingIPv6, s.DDNSSelection)
	case "shoes.install.agent":
		return i.withSSH(ctx, *s, func(run runner) error {
			cfg := map[string]any{"node_id": s.NodeID.String(), "installation_id": s.InstallationID.String(), "agent_type": "shoes", "server_url": s.ServerURL, "agent_grpc_target": s.AgentGRPCTarget, "state_path": "/var/lib/lazgate-shoes-agent/state.db", "transport_path": "/var/lib/lazgate-shoes-agent/transport.db", "mtls": map[string]string{"ca_file": "/etc/lazgate-shoes-agent/server-ca.crt", "cert_file": "/etc/lazgate-shoes-agent/node.crt", "key_file": "/etc/lazgate-shoes-agent/node.key"}}
			raw, err := yaml.Marshal(cfg)
			if err != nil {
				return err
			}
			settings, err := provisioning.PrepareAgentSettings(i.store, s.InstallationID)
			if err != nil {
				return err
			}
			config, err := provisioning.WithAgentSettings(string(raw), settings)
			if err != nil {
				return err
			}
			script := hostlock.Script + provisioning.RenderAgentInstallScript(provisioning.AgentInstallScriptInput{AgentDownloadBase: s.AgentDownloadBase, AgentConfig: config, CAPEM: s.MTLS.CAPEM, ServerCAPEM: i.serverCertificate, NodeCertPEM: s.MTLS.NodeCertPEM, NodeKeyPEM: s.MTLS.NodeKeyPEM}, AgentUser, "lazgate-shoes-agent", AgentUnit)
			if _, err = run(provisioning.WithActionName(ctx, "Install agent files and service"), script); err != nil {
				return err
			}
			_, err = run(provisioning.WithActionName(ctx, "Activate the agent service"), hostlock.Script+provisioning.AgentActivationScript("lazgate-shoes-agent"))
			return err
		})
	case "shoes.install.start":
		return i.withSSH(ctx, *s, func(run runner) error {
			_, err := run(ctx, hostlock.Script+"systemctl daemon-reload\nsystemctl enable --now shoes.service\nsystemctl is-active --quiet shoes.service\n")
			return err
		})
	case "shoes.install.verify":
		if i.ConfirmConfiguration == nil {
			return errors.New("missing Shoes configuration verifier")
		}
		return i.ConfirmConfiguration(ctx, s.NodeID, s.OperationID)
	}
	return errors.New("unknown Shoes installation step")
}
func (i *Installer) HandleCancellation(ctx context.Context, m queue.Message) (operations.Result, error) {
	var state installState
	if err := json.Unmarshal(m.Payload, &state); err != nil {
		return operations.Result{}, err
	}
	var running bool
	err := i.withSSH(provisioning.CancellationContext(ctx), state, func(run runner) error {
		var err error
		running, err = provisioning.CancelStages(ctx, provisioning.RunCommand(run))
		return err
	})
	if err != nil || running {
		return operations.Result{Status: queue.StatusPending, RetryAt: time.Now().Add(10 * time.Second), PublicReason: "Waiting for remote stage to reach a safe cancellation point"}, err
	}
	if err := ddns.New(i.store).Cancel(ctx, state.NodeID, state.Input.DDNS); err != nil {
		return operations.Result{}, err
	}
	return operations.Result{Status: queue.StatusFailed, OperationState: "cancelled", PublicReason: "Installation cancelled"}, nil
}

func (i *Installer) freshFirewallSSH(state installState) provisioning.RunCommand {

	return func(ctx context.Context, script string) (string, error) {
		var output string
		err := i.withSSH(ctx, state, func(run runner) error {
			var err error
			output, err = run(ctx, script)
			return err
		})
		return output, err
	}
}
