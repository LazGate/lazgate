package masque

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"laz/internal/common/domainname"
	"laz/internal/common/firewall"
	"laz/internal/common/hostfirewall"
	"net"
	"net/netip"
	"strings"
	"time"

	"laz/internal/common/diagnostics"
	"laz/internal/common/managedweb"
	"laz/internal/common/networkprobe"
	masqueconfig "laz/internal/common/protocol/masque/config"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/masque/native"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
	"laz/internal/server/common/pki"

	"gopkg.in/yaml.v3"
)

var InstallSteps = []string{"masque.install.addresses", "masque.install.dns", "masque.install.binary", "masque.install.dns_wait", "masque.install.ufw_certificate", "masque.install.certificate", "masque.install.ufw_rules", "masque.install.config", "masque.install.register", "masque.install.agent", "masque.install.start", "masque.install.verify", "masque.install.wait_agent"}

type InstallStore interface {
	provisioning.SSHTrustStore
	ddns.Store
	provisioning.RegistrationStore
	CreateMasqueNodeConfig(model.MasqueNodeConfig) (model.MasqueNodeConfig, error)
	GetNodeRuntime(util.UUID) (model.NodeRuntime, error)
	GetActiveNodeInstance(util.UUID) (model.NodeInstance, error)
}

type Installer struct {
	ConfirmConfiguration func(context.Context, util.UUID, util.UUID) error
	store                InstallStore
	serverCertificate    string
}

func NewInstaller(st InstallStore) *Installer           { return &Installer{store: st} }
func (i *Installer) SetAgentServerCertPEM(value string) { i.serverCertificate = value }

type InstallRequest struct {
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
	Settings            masqueconfig.Config           `json:"settings"`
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
	if r.PublicDomain == "" {
		if net.ParseIP(r.SSHHost).To4() == nil {
			return errors.New("public domain is required for IPv6 SSH")
		}
		r.PublicDomain = native.BootstrapAddress(r.SSHHost)
	}
	r.PublicDomain, err = domainname.Domain(r.PublicDomain)
	if err != nil {
		return err
	}
	if err = masqueconfig.ValidateEndpoint(r.PublicDomain); err != nil {
		return err
	}
	if r.OutgoingIPv6 == "" {
		r.OutgoingIPv6 = provisioning.IPv6Auto
	}
	if r.OutgoingIPv6 != provisioning.IPv6Auto && r.OutgoingIPv6 != provisioning.IPv6On && r.OutgoingIPv6 != provisioning.IPv6Off {
		return errors.New("invalid outgoing IPv6 mode")
	}
	return masqueconfig.Validate(r.Settings)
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
	ClientCA          pki.Identity           `json:"client_ca"`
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
		err = operations.EnqueueBootstrap(ctx, journal, op, state.NodeID, "masque", state, access, c.Request.AllowPackageUpgrade != nil && *c.Request.AllowPackageUpgrade)
	}
	if err != nil {
		operations.StartBootstrap(ctx, journal, op, func(context.Context) (util.UUID, *queue.Message, error) { return util.UUID{}, nil, err }, publish)
	}
}

func (i *Installer) initialState(op util.UUID, c InstallCommand) (installState, error) {
	s := installState{OperationID: op, NodeID: util.New(), InstanceID: util.New(), InstallationID: util.New(), Input: c.Request, ServerURL: c.ServerURL, AgentGRPCTarget: c.AgentGRPCTarget, AgentDownloadBase: c.AgentDownloadBase}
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
	now := time.Now()
	s.ClientCA, err = pki.NewAuthority("MASQUE "+s.NodeID.String(), now, now.AddDate(10, 0, 0))
	return s, err
}

func (i *Installer) bootstrap(ctx context.Context, op util.UUID, c InstallCommand) (installState, error) {
	s, err := i.initialState(op, c)
	if err != nil {
		return s, err
	}
	access := provisioning.SSHConfig{Host: s.Input.SSHHost, Port: s.Input.SSHPort, User: s.Input.BootstrapUser, Password: s.Input.BootstrapPassword}
	s.Input.BootstrapPassword = ""
	return i.bootstrapState(ctx, s, access)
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
	public, err := provisioning.SSHPublicKey(s.SSHKey)
	if err != nil {
		return s, err
	}
	body, err := provisioning.SSHUserScript(native.AgentUser, public)
	if err != nil {
		return s, err
	}
	script, err := provisioning.OwnBootstrap(s.InstallationID, native.AgentUser, native.ExistingInstallationCheck+native.ArchitectureCheck+"\n"+native.CheckPorts(s.Input.Settings, s.SharedWeb), body)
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
	next = operations.PrepareInstallSystem(job.OperationID, provisioning.SSHConfig{Host: s.Input.SSHHost, Port: s.Input.SSHPort, User: native.AgentUser, PrivateKey: s.SSHKey}, job.Upgrade, append(append([]provisioning.Dependency{}, provisioning.BaseDependencies...), native.Dependencies...), next, job.Plan)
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

func (i *Installer) certificateState(ctx context.Context, id util.UUID, domain string) (installState, error) {
	instance, err := i.store.GetActiveNodeInstance(id)
	if err != nil {
		return installState{}, err
	}
	_, installation, _, err := provisioning.ActiveFirewallAccess(i.store, id)
	if err != nil {
		return installState{}, err
	}
	s := installState{NodeID: id, InstanceID: instance.ID, InstallationID: installation,
		Input: InstallRequest{SSHHost: instance.Host, SSHPort: instance.SSHPort, PublicDomain: domain}, SSHKey: instance.SSHKey}
	err = i.withSSH(ctx, s, func(run runner) error {
		output, e := run(provisioning.WithActionName(ctx, "Check shared Caddy configuration"), managedweb.ProbeScript)
		if e != nil {
			return e
		}
		s.SharedWeb, e = managedweb.ParseProbe(output)
		return e
	})
	if err != nil {
		return installState{}, err
	}
	return s, nil
}

func (i *Installer) PrepareCertificateFirewall(ctx context.Context, id util.UUID, domain string) error {
	s, err := i.certificateState(ctx, id, domain)
	if err != nil {
		return err
	}
	return i.execute(ctx, "masque.install.ufw_certificate", &s)
}

func (i *Installer) EnsureCertificate(ctx context.Context, id util.UUID, domain string) error {
	s, err := i.certificateState(ctx, id, domain)
	if err != nil {
		return err
	}
	for {
		err := i.execute(ctx, "masque.install.certificate", &s)
		if !errors.Is(err, provisioning.ErrCertificatePending) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func (i *Installer) withSSH(ctx context.Context, s installState, fn func(runner) error) error {
	access, err := provisioning.CurrentInstallationAccess(i.store, s.NodeID, s.InstanceID, s.InstallationID, provisioning.SSHConfig{Trust: i.store, Host: s.Input.SSHHost, Port: s.Input.SSHPort, User: native.AgentUser, PrivateKey: s.SSHKey}, s.Replaces)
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
	err := i.execute(ctx, m.Type, &s)
	if result, ok := operations.CertificateWait(err); ok {
		return result, nil
	}
	if result, ok := operations.DNSProviderWait(err); ok {
		return result, err
	}
	if errors.Is(err, ddns.ErrDNSPending) {
		return operations.Result{RetryAt: time.Now().Add(15 * time.Second), PublicReason: err.Error()}, err
	}
	if err != nil {
		if ctx.Err() != nil {
			return operations.Result{RetryAt: time.Now().Add(5 * time.Second)}, ctx.Err()
		}
		return operations.Result{Status: queue.StatusFailed, PublicReason: diagnostics.Text(err.Error())}, nil
	}
	for n, step := range InstallSteps {
		if step == m.Type {
			var evidence map[string]any
			if m.Type == "masque.install.addresses" {
				evidence = map[string]any{"resolved_addresses": operations.DNSConfiguration(s.Input.DDNS), "outgoing_ipv6": s.OutgoingIPv6, "bind_ipv6": s.BindIPv6}
			}
			if m.Type == "masque.install.dns_wait" && s.Input.DDNS != nil {
				evidence = map[string]any{"ddns": operations.DNSConfiguration(s.Input.DDNS)}
			}
			if n+1 == len(InstallSteps) {
				if st, ok := i.store.(interface {
					GetMasqueNodeConfig(util.UUID) (model.MasqueNodeConfig, error)
				}); ok {
					config, e := st.GetMasqueNodeConfig(s.NodeID)
					if e != nil {
						return operations.Result{}, e
					}
					evidence = map[string]any{"installed": operations.ProtocolConfiguration(nil, nil, &config)}
				}
				return operations.Result{ConfigurationEvidence: evidence, Status: queue.StatusApplied}, nil
			}
			return operations.Result{ConfigurationEvidence: evidence, Status: queue.StatusApplied, Next: []queue.Message{s.message(InstallSteps[n+1])}}, nil
		}
	}
	return operations.Result{Status: queue.StatusFailed, PublicReason: "unknown MASQUE installation step"}, nil
}

func (i *Installer) execute(ctx context.Context, step string, s *installState) error {
	if provisioning.IsContinuation(ctx) || !s.Replaces.IsZero() {
		if err := i.refreshInstallation(s); err != nil {
			return err
		}
	}
	switch step {
	case "masque.install.addresses":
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
	case "masque.install.dns":
		if s.Input.DDNS == nil {
			return nil
		}
		if provisioning.NeedsDDNSResolution(s.Input.DDNS) {
			if err := i.withSSH(ctx, *s, func(run runner) error { return provisioning.ResolveDDNSAddresses(ctx, s.Input.DDNS, run) }); err != nil {
				return err
			}
		}
		return ddns.New(i.store).Publish(ctx, s.NodeID, s.Input.DDNS)
	case "masque.install.binary":
		return i.withSSH(ctx, *s, func(run runner) error {
			if provisioning.HasStages(ctx) {
				if err := provisioning.SkipBuildStages(ctx); err != nil {
					return err
				}
				return provisioning.RunStage(ctx, provisioning.RunCommand(run), native.BinaryStage())
			}
			_, err := run(ctx, native.InstallBinary)
			return err
		})
	case "masque.install.dns_wait":
		if s.Input.DDNS == nil {
			return nil
		}
		return ddns.WaitDNS(ctx, s.Input.PublicDomain, s.Input.DDNS)
	case "masque.install.ufw_certificate":
		return i.withSSH(ctx, *s, func(run runner) error {
			if err := hostfirewall.CheckACMEEgress(ctx, provisioning.RunCommand(run)); err != nil {
				return err
			}
			if s.SharedWeb {
				if _, err := run(ctx, managedweb.PrepareScript); err != nil {
					return err
				}
				route, err := managedweb.ACMERoute(managedweb.MasqueRoute, s.Input.PublicDomain)
				if err != nil {
					return err
				}
				if _, err = run(ctx, route); err != nil {
					return err
				}
			}
			return provisioning.EnsureUFWListener(ctx, provisioning.RunCommand(run), i.freshFirewallSSH(*s), uninstall.Masque, s.Input.SSHHost, s.InstallationID, firewall.TCP, provisioning.ACMEHTTPPort)
		})
	case "masque.install.ufw_rules":
		return i.withSSH(ctx, *s, func(run runner) error { return i.prepareUFWListeners(ctx, *s, run) })
	case "masque.install.certificate":
		return i.withSSH(ctx, *s, func(run runner) error {
			script, err := native.Certificate(s.Input.PublicDomain, s.SharedWeb)
			if err != nil {
				return err
			}
			if err := provisioning.CertificateJob(ctx, provisioning.RunCommand(run), s.InstallationID, script); err != nil {
				return err
			}
			activate, err := provisioning.CertificateActivationScript("masque", s.Input.PublicDomain)
			if err != nil {
				return err
			}
			_, err = run(ctx, activate)
			return err
		})
	case "masque.install.config":
		return i.withSSH(ctx, *s, func(run runner) error {
			if s.Input.Settings.IP.Enabled {
				for _, family := range []struct {
					flag, pool string
					enabled    bool
				}{{"-4", s.Input.Settings.IP.IPv4Pool, true}, {"-6", s.Input.Settings.IP.IPv6Pool, s.OutgoingIPv6}} {
					if !family.enabled {
						continue
					}
					routes, err := run(ctx, "ip "+family.flag+" -j route show table all")
					if err != nil {
						return err
					}
					if err = networkprobe.CheckRouteOverlap([]byte(routes), "masque0", netip.MustParsePrefix(family.pool)); err != nil {
						return err
					}
				}
			}
			network, err := masqueconfig.NetworkInstallScript(s.Input.Settings, s.OutgoingIPv6)
			if err != nil {
				return err
			}
			if _, err = run(ctx, network); err != nil {
				return err
			}
			raw, err := masqueconfig.Render(s.Input.Settings, masqueconfig.Integration{Domain: s.Input.PublicDomain, BindIPv6: s.BindIPv6, OutgoingIPv6: s.OutgoingIPv6, AuthorizationURL: masqueconfig.DefaultAuthorizationURL, AccountingAddress: "127.0.0.1:9091", HealthAddress: "127.0.0.1:9090", CertificatePath: "/etc/masque/certs/server.crt", PrivateKeyPath: "/etc/masque/certs/server.key", ClientCAPath: "/etc/masque/certs/client-ca.pem"})
			if err != nil {
				return err
			}
			_, err = run(ctx, native.Configuration(raw, s.ClientCA.CertificatePEM))
			return err
		})
	case "masque.install.register":
		cert, err := provisioning.ParseMTLSCertificate(s.MTLS.NodeCertPEM)
		if err != nil {
			return err
		}
		_, _, _, err = provisioning.EnsureRegistration(i.store, model.Node{ID: s.NodeID, Name: s.Input.NodeName, Region: s.Input.Region, Type: model.NodeTypeNativeMasque}, model.NodeInstance{ID: s.InstanceID, NodeID: s.NodeID, Host: s.Input.SSHHost, SSHPort: s.Input.SSHPort, SSHUser: native.AgentUser, SSHKey: s.SSHKey}, model.AgentInstallation{ID: s.InstallationID, NodeInstanceID: s.InstanceID, AgentType: "masque", CertificateFingerprintSHA256: provisioning.CertificateFingerprint(cert), CertificateSerial: cert.SerialNumber.String(), CertificateNotBefore: cert.NotBefore, CertificateNotAfter: cert.NotAfter}, s.Replaces)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(s.Input.Settings)
		if err != nil {
			return err
		}
		// Persist the newly observed network result before checking registration.
		if s.InputEdited || !s.Replaces.IsZero() {
			if err = i.publishInstallationInput(s); err != nil {
				return err
			}
		}
		storedConfig, err := i.store.CreateMasqueNodeConfig(model.MasqueNodeConfig{NodeID: s.NodeID, EndpointHost: s.Input.PublicDomain, SettingsJSON: string(raw), OutgoingIPv6: s.OutgoingIPv6, ClientCAPEM: s.ClientCA.CertificatePEM, ClientCAKeyPEM: s.ClientCA.PrivateKeyPEM})
		if err != nil {
			return err
		}
		if storedConfig.EndpointHost != s.Input.PublicDomain || storedConfig.SettingsJSON != string(raw) || storedConfig.OutgoingIPv6 != s.OutgoingIPv6 || storedConfig.ClientCAPEM != s.ClientCA.CertificatePEM || storedConfig.ClientCAKeyPEM != s.ClientCA.PrivateKeyPEM {
			return errors.New("saved MASQUE configuration differs from installation")
		}
		return provisioning.SaveNetworkPreferences(ctx, i.store, s.NodeID, s.Input.OutgoingIPv6, s.DDNSSelection)
	case "masque.install.agent":
		return i.withSSH(ctx, *s, func(run runner) error {
			cfg := map[string]any{"node_id": s.NodeID.String(), "installation_id": s.InstallationID.String(), "agent_type": "masque", "server_url": s.ServerURL, "agent_grpc_target": s.AgentGRPCTarget, "state_path": "/var/lib/lazgate-masque-agent/state.db", "transport_path": "/var/lib/lazgate-masque-agent/transport.db", "mtls": map[string]string{"ca_file": "/etc/lazgate-masque-agent/server-ca.crt", "cert_file": "/etc/lazgate-masque-agent/node.crt", "key_file": "/etc/lazgate-masque-agent/node.key"}, "masque": map[string]any{"bind_ipv6": s.BindIPv6}}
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
			script := provisioning.RenderAgentInstallScript(provisioning.AgentInstallScriptInput{AgentDownloadBase: s.AgentDownloadBase, AgentConfig: config, CAPEM: s.MTLS.CAPEM, ServerCAPEM: i.serverCertificate, NodeCertPEM: s.MTLS.NodeCertPEM, NodeKeyPEM: s.MTLS.NodeKeyPEM}, native.AgentUser, "lazgate-masque-agent", native.AgentUnit())
			if _, err = run(provisioning.WithActionName(ctx, "Install agent files and service"), script); err != nil {
				return err
			}
			_, err = run(provisioning.WithActionName(ctx, "Activate the agent service"), provisioning.AgentActivationScript("lazgate-masque-agent"))
			return err
		})
	case "masque.install.start":
		return i.withSSH(ctx, *s, func(run runner) error { _, err := run(ctx, "systemctl enable --now laz-masque.service"); return err })
	case "masque.install.verify":
		return i.withSSH(ctx, *s, func(run runner) error { _, err := run(ctx, native.Ready(s.Input.Settings.IP.Enabled)); return err })
	case "masque.install.wait_agent":
		deadline := time.NewTimer(90 * time.Second)
		defer deadline.Stop()
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			state, err := i.store.GetNodeRuntime(s.InstallationID)
			if err == nil && state.AgentStatus == "online" && !state.LastHeartbeatAt.IsZero() && time.Since(state.LastHeartbeatAt) < time.Minute {
				if i.ConfirmConfiguration == nil {
					return errors.New("MASQUE agent connected but configuration confirmation is unavailable")
				}
				if err := i.ConfirmConfiguration(ctx, s.NodeID, s.OperationID); err != nil {
					return fmt.Errorf("MASQUE agent connected but configuration was not confirmed: %w", err)
				}
				return i.withSSH(ctx, *s, func(run runner) error {
					if _, err := run(ctx, native.Ready(s.Input.Settings.IP.Enabled)); err != nil {
						return err
					}
					if s.Input.EnableUFW {
						return provisioning.VerifyInstallationPaths(ctx, provisioning.RunCommand(run), "masque", s.Input.PublicDomain, s.Replaces.IsZero())
					}
					return nil
				})
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-deadline.C:
				return fmt.Errorf("MASQUE agent did not connect within 90 seconds")
			case <-ticker.C:
			}
		}
	}
	return errors.New("unknown MASQUE installation step")
}

func (i *Installer) HandleCancellation(ctx context.Context, m queue.Message) (operations.Result, error) {
	if m.Type == "masque.install.certificate" {
		var s installState
		if err := json.Unmarshal(m.Payload, &s); err != nil {
			return operations.Result{}, err
		}
		ctx = provisioning.CancellationContext(ctx)
		err := i.withSSH(ctx, s, func(run runner) error {
			return provisioning.AwaitCertificateCancellation(ctx, provisioning.RunCommand(run), s.InstallationID)
		})
		if err != nil {
			return operations.Result{Status: queue.StatusPending, RetryAt: time.Now().Add(15 * time.Second), PublicReason: "Waiting for certificate issuance before cancellation"}, err
		}
	}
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
