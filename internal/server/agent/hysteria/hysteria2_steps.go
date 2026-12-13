package hysteria

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/firewall"
	"laz/internal/common/hostfirewall"
	"laz/internal/common/managedweb"
	"laz/internal/server/common/storageerrors"
	"net"
	"net/url"
	"strconv"

	"golang.org/x/crypto/ssh"

	hy2config "laz/internal/common/protocol/hysteria/config"
	"laz/internal/common/util"
	"laz/internal/server/agent/hysteria/native"
	agentprovisioning "laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
)

const (
	StepTypeAddresses      = "hysteria.install.addresses"
	StepTypeDNS            = "hysteria.install.dns"
	StepTypeDNSWait        = "hysteria.install.dns_wait"
	StepTypeConnect        = "hysteria.install.connect"
	StepTypeCheckSystem    = "hysteria.install.check_system"
	StepTypeCreateUser     = "hysteria.install.create_user"
	StepTypeInstallDetect  = "hysteria.install.install_or_detect"
	StepTypeUFWCertificate = "hysteria.install.ufw_certificate"
	StepTypeUFWRules       = "hysteria.install.ufw_rules"
	StepTypeCertificate    = "hysteria.install.certificate"
	StepTypeWriteConfig    = "hysteria.install.write_config"
	StepTypeInstallAgent   = "hysteria.install.install_agent"
	StepTypeStartService   = "hysteria.install.start_service"
	StepTypeVerify         = "hysteria.install.verify"
	StepTypeRegisterNode   = "hysteria.install.register_node"
	StepTypeWaitAgent      = "hysteria.install.wait_agent"
	StepTypeDone           = "hysteria.install.done"
)

type InstallState struct {
	InputEdited         bool               `json:"input_edited,omitempty"`
	Replaces            util.UUID          `json:"replaces,omitempty"`
	DDNSSelection       *ddns.Installation `json:"ddns_selection,omitempty"`
	OutgoingIPv6Enabled *bool              `json:"outgoing_ipv6_enabled,omitempty"`
	EventPrincipal      util.UUID          `json:"event_principal"`
	Input               InstallInput       `json:"input"`
	GeneratedDomain     bool               `json:"generated_domain"`
	NodeID              util.UUID          `json:"node_id"`
	NodeInstanceID      util.UUID          `json:"node_instance_id"`
	InstallationID      util.UUID          `json:"installation_id"`
	AgentType           string             `json:"agent_type"`
	PublicDomain        string             `json:"public_domain"`
	ServiceName         string             `json:"service_name"`
	ObfsPassword        string             `json:"obfs_password"`
	StatsSecret         string             `json:"stats_secret"`
	PrivateKey          string             `json:"private_key"`
	PublicKey           string             `json:"public_key"`
	CAPEM               string             `json:"ca_pem"`
	NodeCertPEM         string             `json:"node_cert_pem"`
	NodeKeyPEM          string             `json:"node_key_pem"`
	Node                model.Node         `json:"node"`
	Steps               []Step             `json:"steps"`
	Logs                []string           `json:"logs"`
}

type StepResult struct {
	Confirmed *model.Hysteria2NodeConfig
	State     InstallState
	Step      Step
	Done      bool
}

func InitialInstallState(command Hysteria2Command) (InstallState, error) {
	command = normalizeCommand(command)
	if err := validateCommand(command); err != nil {
		return InstallState{}, err
	}
	input := command.Request
	installInput := command.installInput()
	installInput.ManagedCertificate = true
	generatedDomain := false
	if installInput.PublicDomain == "" {
		if ip := net.ParseIP(input.SSHHost); ip != nil && ip.To4() == nil {
			return InstallState{}, errors.New("public domain is required when installing through IPv6")
		}
		installInput.PublicDomain = input.InstallationDomain()
		generatedDomain = true
	}
	obfsPassword, err := agentprovisioning.RandomSecret()
	if err != nil {
		return InstallState{}, err
	}
	if installInput.Settings != nil {
		obfsPassword = installInput.Settings.Obfs.Password
	}
	statsSecret, err := agentprovisioning.RandomSecret()
	if err != nil {
		return InstallState{}, err
	}
	privateKey, publicKey, err := agentprovisioning.GenerateSSHKey()
	if err != nil {
		return InstallState{}, err
	}
	nodeID := util.New()
	installationID := util.New()
	certs, err := agentprovisioning.GenerateMTLSFiles(installationID)
	if err != nil {
		return InstallState{}, err
	}
	return InstallState{
		Input:           installInput,
		GeneratedDomain: generatedDomain,
		NodeID:          nodeID,
		NodeInstanceID:  util.New(),
		InstallationID:  installationID,
		AgentType:       "hysteria2",
		PublicDomain:    installInput.PublicDomain,
		ObfsPassword:    obfsPassword,
		StatsSecret:     statsSecret,
		PrivateKey:      privateKey,
		PublicKey:       publicKey,
		CAPEM:           certs.CAPEM,
		NodeCertPEM:     certs.NodeCertPEM,
		NodeKeyPEM:      certs.NodeKeyPEM,
		Steps:           InitialSteps(),
	}, nil
}

func (i *Installer) ExecuteHysteriaStep(ctx context.Context, stepType string, state InstallState) (StepResult, error) {
	if agentprovisioning.IsContinuation(ctx) || !state.Replaces.IsZero() {
		if err := i.refreshInstallation(&state); err != nil {
			return StepResult{}, err
		}
	}
	state.Input.PublicDomain = state.PublicDomain
	state.Steps = normalizeInstallSteps(state.Steps)
	r := &runner{installer: i, Client: native.New(native.Options{Secrets: []string{state.ObfsPassword, state.StatsSecret, state.PrivateKey, state.NodeKeyPEM}}), Input: state.Input, ServerCAPEM: i.agentServerCertPEM, steps: state.Steps, logs: state.Logs}
	var err error
	switch stepType {
	case StepTypeAddresses:
		if state.DDNSSelection == nil && state.Input.DDNS != nil {
			v := *state.Input.DDNS
			state.DDNSSelection = &v
		}
		r.start(stepType)
		err = i.withLazgate(ctx, state, func(conn *ssh.Client) error {
			return agentprovisioning.ResolveDDNSAddresses(ctx, state.Input.DDNS, func(ctx context.Context, script string) (string, error) {
				return agentprovisioning.RunSSH(ctx, conn, script)
			})
		})
		if err == nil {
			r.ok(stepType, "Публичные адреса определены")
		}
	case StepTypeDNS:
		if agentprovisioning.NeedsDDNSResolution(state.Input.DDNS) {
			err = i.withLazgate(ctx, state, func(conn *ssh.Client) error {
				return agentprovisioning.ResolveDDNSAddresses(ctx, state.Input.DDNS, func(ctx context.Context, script string) (string, error) {
					return agentprovisioning.RunSSH(ctx, conn, script)
				})
			})
			if err != nil {
				break
			}
		}
		r.start(stepType)
		st, ok := i.store.(ddns.Store)
		if !ok {
			err = errors.New("DDNS: хранилище адресов недоступно")
		} else {
			err = ddns.New(st).Publish(ctx, state.NodeID, state.Input.DDNS)
		}
		if err == nil {
			r.ok(stepType, "DNS-записи созданы")
		}
	case StepTypeDNSWait:
		r.start(stepType)
		err = ddns.WaitDNS(ctx, state.PublicDomain, state.Input.DDNS)
		if err == nil {
			r.ok(stepType, "DNS-записи доступны")
		}
	case StepTypeConnect, StepTypeCheckSystem, StepTypeCreateUser:
		return StepResult{}, errors.New("bootstrap install steps must run synchronously before enqueue")
	case StepTypeInstallDetect:
		err = i.withLazgate(ctx, state, func(conn *ssh.Client) error { return r.installHysteria(ctx, conn) })
	case StepTypeUFWCertificate:
		r.start(stepType)
		if !state.Input.ManagedCertificate {
			break
		}
		err = i.withLazgate(ctx, state, func(conn *ssh.Client) error {
			run := func(ctx context.Context, script string) (string, error) {
				return agentprovisioning.RunPrivilegedSSH(ctx, conn, script)
			}
			out, err := run(agentprovisioning.WithActionName(ctx, "Check shared Caddy configuration"), managedweb.ProbeScript)
			if err != nil {
				return err
			}
			if err := hostfirewall.CheckACMEEgress(ctx, run); err != nil {
				return err
			}
			shared, err := managedweb.ParseProbe(out)
			if err != nil {
				return err
			}
			if shared {
				route, err := managedweb.ACMERoute(managedweb.HysteriaRoute, state.PublicDomain)
				if err != nil {
					return err
				}
				if _, err := run(agentprovisioning.WithActionName(ctx, "Prepare shared Caddy"), managedweb.PrepareScript); err != nil {
					return err
				}
				if _, err := run(agentprovisioning.WithActionName(ctx, "Apply Caddy site configuration"), route); err != nil {
					return err
				}
			}
			return i.ensureUFWPort(ctx, conn, state, firewall.TCP, agentprovisioning.ACMEHTTPPort)
		})
	case StepTypeCertificate:
		if !state.Input.ManagedCertificate {
			break
		}
		err = i.withLazgate(ctx, state, func(conn *ssh.Client) error {
			run := func(ctx context.Context, script string) (string, error) {
				return agentprovisioning.RunPrivilegedSSH(ctx, conn, script)
			}
			shared, err := r.Client.ProbeWeb(ctx, conn)
			if err != nil {
				return err
			}
			script, err := agentprovisioning.CertificateScript("hysteria", state.PublicDomain, shared)
			if err != nil {
				return err
			}
			return agentprovisioning.CertificateJob(ctx, run, state.InstallationID, script)
		})
	case StepTypeUFWRules:
		r.start(stepType)
		err = i.withLazgate(ctx, state, func(conn *ssh.Client) error {
			if state.OutgoingIPv6Enabled == nil {
				enabled, err := agentprovisioning.DetectOutgoingIPv6(ctx, state.Input.OutgoingIPv6, func(ctx context.Context, script string) (string, error) {
					return agentprovisioning.RunSSH(ctx, conn, script)
				})
				if err != nil {
					return err
				}
				state.OutgoingIPv6Enabled = &enabled
			}
			if state.Input.Settings == nil {
				settings := hy2config.Defaults()
				settings.ListenPort = state.Input.HysteriaPort
				if state.Input.ObfsEnabled {
					settings.Obfs.Type = state.Input.ObfsType
					settings.Obfs.Password = state.ObfsPassword
				}
				if state.Input.MasqueradeURL != "" {
					settings.Masquerade.Type = "proxy"
					settings.Masquerade.URL = state.Input.MasqueradeURL
				}
				state.Input.Settings = &settings
			}
			hy2config.SetOutgoingIPv6(state.Input.Settings, *state.OutgoingIPv6Enabled)
			r.Input.Settings = state.Input.Settings
			if err := i.ensureUFWListener(ctx, conn, state, state.Input.Settings.ListenPort); err != nil {
				return err
			}
			shared, err := r.Client.ProbeWeb(ctx, conn)
			if err != nil {
				return err
			}
			masquerade := resolvedHysteriaMasquerade(state.Input.Settings.Masquerade, shared)
			httpAddress, httpsAddress, _ := masquerade.WebListeners()
			for _, address := range []string{httpAddress, httpsAddress} {
				if address == "" {
					continue
				}
				host, number, err := net.SplitHostPort(address)
				if err != nil {
					return err
				}
				port, err := strconv.Atoi(number)
				if err != nil {
					return err
				}
				if host != "" {
					if err := i.ensureBoundUFWPort(ctx, conn, state, host, firewall.TCP, port); err != nil {
						return err
					}
					continue
				}
				if err := i.ensureUFWPort(ctx, conn, state, firewall.TCP, port); err != nil {
					return err
				}
			}
			if shared {
				return i.ensureSharedHTTPS(ctx, conn, state)
			}
			return nil
		})
	case StepTypeWriteConfig:
		err = i.withLazgate(ctx, state, func(conn *ssh.Client) error {
			serviceName, err := r.writeConfig(ctx, conn, state.ObfsPassword, state.StatsSecret)
			state.ServiceName = serviceName
			if err == nil && state.Input.Settings == nil {
				settings, e := r.readSettings(ctx, conn)
				if e != nil {
					return e
				}
				state.Input.Settings = &settings
				state.ObfsPassword = settings.Obfs.Password
				state.Input.ObfsEnabled = settings.Obfs.Type != "off"
				state.Input.ObfsType = settings.Obfs.Type
			}
			return err
		})
	case StepTypeInstallAgent:
		err = i.withLazgate(ctx, state, func(conn *ssh.Client) error {
			return r.installAgent(ctx, conn, state.NodeID, state.InstallationID, state.AgentType, state.ServiceName, state.StatsSecret, agentprovisioning.MTLSFiles{CAPEM: state.CAPEM, NodeCertPEM: state.NodeCertPEM, NodeKeyPEM: state.NodeKeyPEM})
		})
	case StepTypeStartService:
		err = i.withLazgate(ctx, state, func(conn *ssh.Client) error { return r.startService(ctx, conn, state.ServiceName) })
	case StepTypeVerify:
		err = i.withLazgate(ctx, state, func(conn *ssh.Client) error { return r.verify(ctx, conn, state.ServiceName) })
	case StepTypeRegisterNode:
		r.start(stepType)
		state.Node, err = i.registerNode(state)
		if err == nil {
			r.ok(stepType, "The server is registered with the panel.")
		}
	case StepTypeWaitAgent:
		err = r.waitAgent(ctx, state.InstallationID, state.NodeID)
	case StepTypeDone:
		r.start(stepType)
		if state.Input.EnableUFW {
			err = i.withLazgate(ctx, state, func(conn *ssh.Client) error {
				return agentprovisioning.VerifyInstallationPaths(ctx, func(ctx context.Context, script string) (string, error) {
					return agentprovisioning.RunPrivilegedSSH(ctx, conn, script)
				}, "hysteria", state.Input.PublicDomain, state.Replaces.IsZero())
			})
		}
		if err == nil {
			r.ok(stepType, "Hysteria2 VPS сервер установлен и зарегистрирован.")
		}
	default:
		return StepResult{}, errors.New("неизвестный шаг установки Hysteria2")
	}
	if err == nil && (stepType == StepTypeUFWCertificate || stepType == StepTypeUFWRules) {
		r.ok(stepType, stepDisplayName(stepType))
	}
	if err != nil && findStep(r.steps, stepType).Status != StepFailed {
		r.fail(stepType, err)
	}
	state.Steps = r.steps
	state.Logs = r.logs
	if err != nil {
		return StepResult{State: state, Step: findStep(r.steps, stepType)}, err
	}
	return StepResult{Confirmed: r.confirmed, State: state, Step: findStep(r.steps, stepType), Done: stepType == StepTypeDone}, nil
}

func (i *Installer) registerNode(state InstallState) (model.Node, error) {
	cert, err := agentprovisioning.ParseMTLSCertificate(state.NodeCertPEM)
	if err != nil {
		return model.Node{}, err
	}
	node, _, _, err := agentprovisioning.EnsureRegistration(i.store, model.Node{
		ID: state.NodeID, Name: state.Input.NodeName, Type: model.NodeTypeNativeHy2,
		Region: state.Input.Region,
	}, model.NodeInstance{
		ID: state.NodeInstanceID, NodeID: state.NodeID, Host: state.Input.SSHHost, SSHPort: state.Input.SSHPort, SSHUser: native.AgentUser, SSHKey: state.PrivateKey,
	}, model.AgentInstallation{
		ID:                           state.InstallationID,
		NodeInstanceID:               state.NodeInstanceID,
		AgentType:                    state.AgentType,
		CertificateFingerprintSHA256: agentprovisioning.CertificateFingerprint(cert),
		CertificateSerial:            cert.SerialNumber.String(),
		CertificateNotBefore:         cert.NotBefore,
		CertificateNotAfter:          cert.NotAfter,
	}, state.Replaces)
	if err == nil {
		config := model.Hysteria2NodeConfig{NodeID: state.NodeID, EndpointHost: state.PublicDomain, EndpointPort: state.Input.HysteriaPort, ObfsEnabled: state.Input.ObfsEnabled, ObfsType: state.Input.ObfsType, ObfsPassword: state.ObfsPassword, MasqueradeURL: state.Input.MasqueradeURL}
		config.MasqueradeFileSetID = state.Input.FileSetID
		if state.Input.Settings != nil {
			raw, e := json.Marshal(state.Input.Settings)
			if e != nil {
				return node, e
			}
			config.SettingsJSON = string(raw)
			config.MasqueradeURL = ""
			if state.Input.Settings.Masquerade.Type == "proxy" {
				parsed, e := url.Parse(state.Input.Settings.Masquerade.URL)
				if e != nil {
					return node, e
				}
				parsed.User = nil
				config.MasqueradeURL = parsed.String()
			}
		}
		if config.EndpointPort == 0 {
			config.EndpointPort = 443
		}
		if config.ObfsEnabled && config.ObfsType == "" {
			config.ObfsType = "salamander"
		}
		if existing, readErr := i.store.GetHysteria2NodeConfig(config.NodeID); readErr == nil {
			// Preserve the saved revision and applied acknowledgement on redelivery.
			if existing.EndpointHost != config.EndpointHost || existing.EndpointPort != config.EndpointPort || existing.ObfsEnabled != config.ObfsEnabled || existing.ObfsType != config.ObfsType || existing.ObfsPassword != config.ObfsPassword || existing.MasqueradeURL != config.MasqueradeURL || existing.MasqueradeFileSetID != config.MasqueradeFileSetID || existing.SettingsJSON != config.SettingsJSON {
				err = errors.New("saved Hysteria configuration differs from installation")
			}
		} else if errors.Is(readErr, storageerrors.ErrNotFound) {
			_, err = i.store.CreateHysteria2NodeConfig(config)
		} else {
			err = readErr
		}
	}
	if err == nil {
		binding := state.DDNSSelection
		if binding == nil {
			binding = state.Input.DDNS
		}
		err = agentprovisioning.SaveNetworkPreferences(context.Background(), i.store, node.ID, state.Input.OutgoingIPv6, binding)
	}
	return node, err
}

func (i *Installer) withBootstrap(ctx context.Context, input Hysteria2BootstrapInput, fn func(*ssh.Client) error) error {
	conn, err := agentprovisioning.DialSSH(ctx, agentprovisioning.BootstrapAccess(ctx, agentprovisioning.SSHConfig{Trust: i.store, Host: input.SSHHost, Port: input.SSHPort, User: input.BootstrapUser, Password: input.BootstrapPassword}))
	if err != nil {
		return err
	}
	defer conn.Close()
	return fn(conn)
}

func (i *Installer) withLazgate(ctx context.Context, state InstallState, fn func(*ssh.Client) error) error {
	access, err := agentprovisioning.CurrentInstallationAccess(i.store, state.NodeID, state.NodeInstanceID, state.InstallationID, agentprovisioning.SSHConfig{Trust: i.store, Host: state.Input.SSHHost, Port: state.Input.SSHPort, User: native.AgentUser, PrivateKey: state.PrivateKey}, state.Replaces)
	if err != nil {
		return err
	}
	conn, err := agentprovisioning.DialSSH(ctx, access)
	if err != nil {
		return err
	}
	defer conn.Close()
	return fn(conn)
}

func normalizeInstallSteps(steps []Step) []Step {
	if len(steps) == 0 {
		return InitialSteps()
	}
	out := make([]Step, len(steps))
	for i, step := range steps {
		if step.Type == "" {
			step.Type = inferStepType(step.Name)
		}
		if step.Name == "" || step.Name == step.Type {
			step.Name = stepDisplayName(step.Type)
		}
		out[i] = step
	}
	return out
}

func inferStepType(name string) string {
	switch name {
	case "Подключение к VPS", "Connecting to VPS":
		return StepTypeConnect
	case "Проверка системы", "Checking system":
		return StepTypeCheckSystem
	case "Создание SSH-пользователя Hysteria agent", "Creating Hysteria agent SSH user":
		return StepTypeCreateUser
	case "Установка Hysteria2", "Installing Hysteria2":
		return StepTypeInstallDetect
	case "Запись конфигурации Hysteria2", "Writing Hysteria2 config":
		return StepTypeWriteConfig
	case "Регистрация сервера", "Регистрация node", "Registering node":
		return StepTypeRegisterNode
	case "Installing the management agent", "Установка LazGate Agent", "Installing LazGate Agent":
		return StepTypeInstallAgent
	case "Запуск сервиса Hysteria2", "Starting Hysteria2 service":
		return StepTypeStartService
	case "Проверка сервиса", "Verifying service":
		return StepTypeVerify
	case "Waiting for the management agent", "Ожидание LazGate Agent", "Waiting for LazGate Agent":
		return StepTypeWaitAgent
	case "Готово", "Done":
		return StepTypeDone
	default:
		return name
	}
}

func findStep(steps []Step, stepType string) Step {
	for _, step := range steps {
		if step.Type == stepType {
			return step
		}
	}
	return Step{}
}

var installStepOrder = [...]string{
	StepTypeConnect,
	StepTypeCheckSystem,
	StepTypeCreateUser,
	StepTypeAddresses,
	StepTypeDNS,
	StepTypeInstallDetect,
	StepTypeDNSWait,
	StepTypeUFWCertificate,
	StepTypeCertificate,
	StepTypeUFWRules,
	StepTypeWriteConfig,
	StepTypeRegisterNode,
	StepTypeInstallAgent,
	StepTypeStartService,
	StepTypeVerify,
	StepTypeWaitAgent,
	StepTypeDone,
}

func nextInstallStep(current string) string {
	for i, step := range installStepOrder {
		if step == current && i+1 < len(installStepOrder) {
			return installStepOrder[i+1]
		}
	}
	return ""
}

func (i *Installer) CancelCertificate(ctx context.Context, state InstallState) error {
	return i.withLazgate(ctx, state, func(conn *ssh.Client) error {
		return agentprovisioning.AwaitCertificateCancellation(ctx, func(ctx context.Context, script string) (string, error) {
			return agentprovisioning.RunPrivilegedSSH(ctx, conn, script)
		}, state.InstallationID)
	})
}

func (i *Installer) CancelDNS(ctx context.Context, state InstallState) error {
	if st, ok := i.store.(ddns.Store); ok {
		return ddns.New(st).Cancel(ctx, state.NodeID, state.Input.DDNS)
	}
	return nil
}

func (i *Installer) CancelStages(ctx context.Context, state InstallState) (bool, error) {
	access, err := agentprovisioning.CurrentInstallationAccess(i.store, state.NodeID, state.NodeInstanceID, state.InstallationID, agentprovisioning.SSHConfig{Trust: i.store, Host: state.Input.SSHHost, Port: state.Input.SSHPort, User: native.AgentUser, PrivateKey: state.PrivateKey}, state.Replaces)
	if err != nil {
		return false, err
	}
	conn, err := agentprovisioning.DialSSH(ctx, access)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	return agentprovisioning.CancelStages(ctx, func(ctx context.Context, script string) (string, error) {
		return agentprovisioning.RunPrivilegedSSH(ctx, conn, script)
	})
}
