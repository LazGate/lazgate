package hysteria

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	digest "laz/internal/common/digest"
	hy2config "laz/internal/common/protocol/hysteria/config"
	"laz/internal/common/util"
	"laz/internal/server/agent/hysteria/native"
	agentprovisioning "laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
)

type InstallStore interface {
	agentprovisioning.SSHTrustStore
	agentprovisioning.RegistrationStore
	CreateHysteria2NodeConfig(model.Hysteria2NodeConfig) (model.Hysteria2NodeConfig, error)
	GetNodeRuntime(agentInstallationID util.UUID) (model.NodeRuntime, error)
	GetHysteria2NodeConfig(util.UUID) (model.Hysteria2NodeConfig, error)
	SetHysteria2ConfigResult(util.UUID, int64, util.UUID) error
}

type Installer struct {
	ReceiptDelivery      func(util.UUID, util.UUID, agentprovisioning.SSHHostKey) *agentprovisioning.ReceiptDelivery
	store                InstallStore
	agentServerCertPEM   string
	ConfirmConfiguration func(context.Context, model.Hysteria2NodeConfig) error
}

func NewInstaller(st InstallStore) *Installer {
	return &Installer{store: st}
}

func (i *Installer) SetAgentServerCertPEM(pem string) {
	i.agentServerCertPEM = strings.TrimSpace(pem)
}

type Hysteria2Request struct {
	EnableUFW           bool                               `json:"enable_ufw,omitempty"`
	AllowPackageUpgrade *bool                              `json:"allow_package_upgrade"`
	OutgoingIPv6        agentprovisioning.OutgoingIPv6Mode `json:"outgoing_ipv6"`
	DDNS                *ddns.Installation                 `json:"ddns,omitempty"`
	FileSetID           digest.SHA256                      `json:"file_set_id"`
	Settings            *hy2config.Config                  `json:"settings,omitempty"`
	SSHHost             string                             `json:"ssh_host"`
	SSHPort             int                                `json:"ssh_port"`
	BootstrapUser       string                             `json:"bootstrap_user"`
	BootstrapPassword   string                             `json:"bootstrap_password"`
	NodeName            string                             `json:"node_name"`
	Region              string                             `json:"region"`
	PublicDomain        string                             `json:"public_domain"`
	HysteriaPort        int                                `json:"hysteria_port"`
	MasqueradeURL       string                             `json:"masquerade_url"`
	InstallVersion      string                             `json:"install_version"`
	ACMEEmail           string                             `json:"acme_email"`
	ObfsEnabled         bool                               `json:"obfs_enabled"`
	ObfsType            string                             `json:"obfs_type"`
	TrafficStatsListen  string                             `json:"traffic_stats_listen"`
	Progress            func(Step)                         `json:"-"`
}

type Hysteria2Command struct {
	Request           Hysteria2Request
	ServerURL         string
	AgentGRPCTarget   string
	AgentDownloadBase string
}

type Hysteria2BootstrapInput struct {
	SSHHost           string
	SSHPort           int
	BootstrapUser     string
	BootstrapPassword string
	PublicDomain      string
	HysteriaPort      int
}

type StepStatus string

const (
	StepPending StepStatus = "pending"
	StepRunning StepStatus = "running"
	StepOK      StepStatus = "ok"
	StepFailed  StepStatus = "failed"
)

type Step struct {
	Type      string     `json:"type"`
	Name      string     `json:"name"`
	Status    StepStatus `json:"status"`
	Message   string     `json:"message,omitempty"`
	StartedAt time.Time  `json:"started_at,omitempty"`
	EndedAt   time.Time  `json:"ended_at,omitempty"`
}

type runner struct {
	confirmed   *model.Hysteria2NodeConfig
	Input       InstallInput
	ServerCAPEM string
	SharedCaddy bool
	installer   *Installer
	*native.Client
	steps    []Step
	logs     []string
	progress func(Step)
}

func (i *Installer) BootstrapHysteriaInstall(ctx context.Context, command Hysteria2Command) (InstallState, error) {
	if err := agentprovisioning.ValidateAgentServerTrustMaterial(i.agentServerCertPEM); err != nil {
		return InstallState{}, err
	}
	state, err := InitialInstallState(command)
	if err != nil {
		return state, err
	}
	return i.bootstrapHysteriaState(ctx, command, state)
}

func (i *Installer) bootstrapHysteriaState(ctx context.Context, command Hysteria2Command, state InstallState) (InstallState, error) {
	input := command.Request
	bootstrap := input.bootstrapInput()
	r := &runner{installer: i, Client: native.New(native.Options{Secrets: []string{bootstrap.BootstrapPassword, state.ObfsPassword, state.StatsSecret, state.PrivateKey, state.NodeKeyPEM}}), Input: state.Input, ServerCAPEM: i.agentServerCertPEM, steps: state.Steps, logs: state.Logs, progress: input.Progress}

	r.start(StepTypeConnect)
	if err := i.withBootstrap(ctx, bootstrap, func(conn *ssh.Client) error {
		r.ok(StepTypeConnect, "SSH-подключение установлено.")
		run := func(ctx context.Context, script string) (string, error) {
			return agentprovisioning.RunPrivilegedSSH(ctx, conn, script)
		}
		r.start(StepTypeCheckSystem)
		if err := agentprovisioning.PrepareBootstrapAccess(ctx, run); err != nil {
			r.fail(StepTypeCheckSystem, err)
			return err
		}
		body, err := agentprovisioning.SSHUserScript(native.AgentUser, state.PublicKey)
		if err != nil {
			return err
		}
		script, err := agentprovisioning.OwnBootstrap(state.InstallationID, native.AgentUser, "! command -v hysteria\ntest ! -e /etc/hysteria/config.yaml\ntest ! -e /etc/lazgate-hysteria-agent\n! id lazgate-hysteria-agent", body)
		if err != nil {
			return err
		}
		_, err = run(agentprovisioning.WithActionName(ctx, "Prepare the management account and SSH key"), script)
		return err
	}); err != nil {
		r.fail(StepTypeConnect, err)
		state.Steps, state.Logs = r.steps, r.logs
		return state, r.SafeError(err)
	}
	if err := i.withLazgate(ctx, state, func(conn *ssh.Client) error { return nil }); err != nil {
		r.fail(StepTypeCreateUser, err)
		state.Steps = r.steps
		state.Logs = r.logs
		return state, r.SafeError(err)
	}
	r.ok(StepTypeCreateUser, "SSH-пользователь готов.")

	state.Steps = r.steps
	state.Logs = r.logs
	return state, nil
}

// EffectiveListenPort is used by both the preflight and installation.
func (input Hysteria2Request) EffectiveListenPort() int {
	if input.HysteriaPort != 0 {
		return input.HysteriaPort
	}
	if input.Settings != nil && input.Settings.ListenPort != 0 {
		return input.Settings.ListenPort
	}
	return hy2config.Defaults().ListenPort
}

func normalize(input Hysteria2Request) Hysteria2Request {
	if input.Settings != nil {
		copy := *input.Settings
		input.Settings = &copy
		if input.HysteriaPort != 0 {
			input.Settings.ListenPort = input.HysteriaPort
		}
		input.ObfsEnabled = copy.Obfs.Type != "off"
		input.ObfsType = copy.Obfs.Type
	}
	if input.Settings != nil {
		if normalized, err := input.Settings.NormalizeNames(); err == nil {
			input.Settings = &normalized
		}
	}
	input.SSHHost = strings.TrimSpace(input.SSHHost)
	input.BootstrapUser = strings.TrimSpace(input.BootstrapUser)
	if ip, err := agentprovisioning.NormalizeServerIP(input.SSHHost); err == nil {
		input.SSHHost = ip
	}
	if region, err := agentprovisioning.NormalizeServerRegion(input.Region); err == nil {
		input.Region = region
	}
	input.PublicDomain = strings.TrimSpace(input.PublicDomain)
	if normalized, err := hy2config.NormalizeDomain(input.PublicDomain); err == nil {
		input.PublicDomain = normalized
	}
	input.MasqueradeURL = strings.TrimSpace(input.MasqueradeURL)
	input.InstallVersion = strings.TrimSpace(input.InstallVersion)
	input.ACMEEmail = strings.TrimSpace(input.ACMEEmail)
	input.ObfsType = strings.TrimSpace(input.ObfsType)
	input.TrafficStatsListen = strings.TrimSpace(input.TrafficStatsListen)
	if input.SSHPort == 0 {
		input.SSHPort = 22
	}
	if input.BootstrapUser == "" {
		input.BootstrapUser = "root"
	}
	input.HysteriaPort = input.EffectiveListenPort()
	if input.MasqueradeURL == "" {
		input.MasqueradeURL = "https://news.ycombinator.com/"
	}
	if input.InstallVersion == "" || input.InstallVersion == "latest" {
		input.InstallVersion = native.Release
	}
	if input.ObfsType == "" {
		input.ObfsType = "salamander"
	}
	if input.TrafficStatsListen == "" {
		input.TrafficStatsListen = "127.0.0.1:25413"
	}
	return input
}

// EffectiveInstallationRequest includes the endpoint generated for an omitted domain.
func (input Hysteria2Request) EffectiveInstallationRequest() Hysteria2Request {
	input = normalize(input)
	if input.PublicDomain == "" {
		input.PublicDomain = generatedDomainForHost(input.SSHHost)
	}
	return input
}
func normalizeCommand(command Hysteria2Command) Hysteria2Command {
	command.Request = normalize(command.Request)
	command.ServerURL = strings.TrimRight(strings.TrimSpace(command.ServerURL), "/")
	command.AgentGRPCTarget = strings.TrimSpace(command.AgentGRPCTarget)
	command.AgentDownloadBase = strings.TrimRight(strings.TrimSpace(command.AgentDownloadBase), "/")
	return command
}

func (input Hysteria2Request) bootstrapInput() Hysteria2BootstrapInput {
	return Hysteria2BootstrapInput{
		SSHHost:           input.SSHHost,
		SSHPort:           input.SSHPort,
		BootstrapUser:     input.BootstrapUser,
		BootstrapPassword: input.BootstrapPassword,
		PublicDomain:      input.PublicDomain,
		HysteriaPort:      input.HysteriaPort,
	}
}

func (command Hysteria2Command) installInput() InstallInput {
	input := command.Request
	return InstallInput{
		EnableUFW:           input.EnableUFW,
		OutgoingIPv6:        input.OutgoingIPv6,
		DDNS:                input.DDNS,
		FileSetID:           input.FileSetID,
		Settings:            input.Settings,
		SSHHost:             input.SSHHost,
		SSHPort:             input.SSHPort,
		NodeName:            input.NodeName,
		Region:              input.Region,
		PublicDomain:        input.PublicDomain,
		HysteriaPort:        input.HysteriaPort,
		MasqueradeURL:       input.MasqueradeURL,
		InstallVersion:      input.InstallVersion,
		ACMEEmail:           input.ACMEEmail,
		ObfsEnabled:         input.ObfsEnabled,
		ObfsType:            input.ObfsType,
		TrafficStatsEnabled: true,
		TrafficStatsListen:  input.TrafficStatsListen,
		ServerURL:           command.ServerURL,
		AgentGRPCTarget:     command.AgentGRPCTarget,
		AgentDownloadBase:   command.AgentDownloadBase,
	}
}

func InitialSteps() []Step {

	steps := make([]Step, 0, len(installStepOrder))
	for _, stepType := range installStepOrder {
		steps = append(steps, Step{Type: stepType, Name: stepDisplayName(stepType), Status: StepPending})
	}
	return steps
}

func stepDisplayName(stepType string) string {
	switch stepType {
	case StepTypeAddresses:
		return "Определение публичных адресов"
	case StepTypeDNS:
		return "Создание DNS-записей"
	case StepTypeDNSWait:
		return "Проверка DNS-записей"
	case StepTypeConnect:
		return "Подключение к VPS"
	case StepTypeCheckSystem:
		return "Проверка системы"
	case StepTypeCreateUser:
		return "Создание SSH-пользователя Hysteria agent"
	case StepTypeInstallDetect:
		return "Установка Hysteria2"
	case StepTypeUFWCertificate:
		return "Правила UFW для выпуска сертификата"
	case StepTypeUFWRules:
		return "Правила UFW для VPN"
	case StepTypeCertificate:
		return "Получение TLS-сертификата"
	case StepTypeWriteConfig:
		return "Запись конфигурации Hysteria2"
	case StepTypeRegisterNode:
		return "Регистрация сервера"
	case StepTypeInstallAgent:
		return "Installing the management agent"
	case StepTypeStartService:
		return "Запуск сервиса Hysteria2"
	case StepTypeVerify:
		return "Проверка сервиса"
	case StepTypeWaitAgent:
		return "Waiting for the management agent"
	case StepTypeDone:
		return "Готово"
	default:
		return stepType
	}
}

func (r *runner) waitAgent(ctx context.Context, installationID util.UUID, nodeID util.UUID) error {
	r.start(StepTypeWaitAgent)
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		runtime, err := r.installer.store.GetNodeRuntime(installationID)
		if err == nil && runtime.AgentStatus == "online" && !runtime.LastHeartbeatAt.IsZero() {
			config, e := r.installer.store.GetHysteria2NodeConfig(nodeID)
			if e != nil {
				return e
			}
			if !config.ConfigErrorID.IsZero() {
				return fmt.Errorf("Hysteria configuration apply failed: %s", config.ConfigErrorID)
			}
			if config.SettingsJSON != "" && config.AppliedConfigVersionMS < config.ConfigVersionMS {
				if r.installer.ConfirmConfiguration == nil {
					return errors.New("Hysteria agent connected but configuration confirmation is unavailable")
				}
				if err := r.installer.ConfirmConfiguration(ctx, config); err != nil {
					return fmt.Errorf("Hysteria agent connected but configuration was not confirmed: %w", err)
				}
				if err := r.installer.store.SetHysteria2ConfigResult(nodeID, config.ConfigVersionMS, util.UUID{}); err != nil {
					return err
				}
			}
			r.confirmed = &config
			r.ok(StepTypeWaitAgent, "Agent подключился, heartbeat получен.")
			return nil
		}
		select {
		case <-ctx.Done():
			r.fail(StepTypeWaitAgent, ctx.Err())
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
	err := errors.New("The agent did not reconnect to the panel in time")
	r.fail(StepTypeWaitAgent, err)
	return r.SafeError(err)
}

func validateCommand(command Hysteria2Command) error {
	if err := validateRequest(command.Request); err != nil {
		return err
	}
	return validateInstallInput(command.installInput())
}

// Validate checks the same candidate used by the installer without starting it.
func (command Hysteria2Command) Validate() error {
	return validateCommand(normalizeCommand(command))
}

func validateRequest(input Hysteria2Request) error {
	if err := model.ValidateName("node_name", input.NodeName); err != nil {
		return err
	}
	if input.SSHHost == "" || input.BootstrapPassword == "" || input.NodeName == "" {
		return errors.New("ssh host, bootstrap password and node name are required")
	}
	return nil
}

func validateInstallInput(input InstallInput) error {
	if input.InstallVersion != "" && input.InstallVersion != "latest" && input.InstallVersion != native.Release {
		return errors.New("unsupported Hysteria release")
	}
	if err := input.OutgoingIPv6.Validate(); err != nil {
		return err
	}
	if err := model.ValidateName("node_name", input.NodeName); err != nil {
		return err
	}
	if input.Settings != nil {
		if err := hy2config.Validate(*input.Settings); err != nil {
			return err
		}
	}
	if _, err := agentprovisioning.NormalizeServerIP(input.SSHHost); err != nil {
		return err
	}
	if _, err := agentprovisioning.NormalizeServerRegion(input.Region); err != nil {
		return err
	}
	if input.SSHHost == "" || input.NodeName == "" {
		return errors.New("ssh host and node name are required")
	}
	if input.ServerURL == "" {
		return errors.New("server_url is required")
	}
	if input.AgentGRPCTarget != "" {
		if _, _, err := net.SplitHostPort(input.AgentGRPCTarget); err != nil {
			return errors.New("agent_grpc_target must be host:port")
		}
	}
	if input.SSHPort < 1 || input.SSHPort > 65535 || input.HysteriaPort < 1 || input.HysteriaPort > 65535 {
		return errors.New("ports must be between 1 and 65535")
	}
	if input.ACMEEmail != "" {
		if _, err := mail.ParseAddress(input.ACMEEmail); err != nil {
			return errors.New("invalid ACME email")
		}
	}
	// Structured settings were validated above and are the configuration source.
	if input.Settings == nil {
		if _, err := url.ParseRequestURI(input.MasqueradeURL); err != nil {
			return errors.New("invalid masquerade URL")
		}
	}
	if input.PublicDomain != "" && !validDomain(input.PublicDomain) {
		return errors.New("invalid public domain")
	}
	if !strings.Contains(input.TrafficStatsListen, "127.0.0.1:") {
		return errors.New("traffic stats listen address must stay on 127.0.0.1")
	}
	return nil
}

// InstallationDomain is shared by preflight and installation, including the
// generated IPv4 domain and canonical IDN representation.
func (input Hysteria2Request) InstallationDomain() string {
	input = normalize(input)
	if input.PublicDomain != "" {
		return input.PublicDomain
	}
	return generatedDomainForHost(input.SSHHost)
}

func generatedDomainForHost(host string) string {
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() == nil {
		return strings.TrimSpace(host)
	}
	return "h2." + strings.ReplaceAll(ip.String(), ".", "-") + ".sslip.io"
}

func validDomain(domain string) bool {
	return hy2config.Domain(domain) && strings.Contains(domain, ".")
}

func (r *runner) start(stepType string) {
	for i := range r.steps {
		if r.steps[i].Type == stepType {
			r.steps[i].Status = StepRunning
			r.steps[i].StartedAt = time.Now().UTC()
			r.emit(r.steps[i])
			return
		}
	}
}

func (r *runner) ok(stepType string, message string) {
	r.finish(stepType, StepOK, message)
}

func (r *runner) fail(stepType string, err error) {
	r.finish(stepType, StepFailed, r.Sanitize(err.Error()))
}

func (r *runner) finish(stepType string, status StepStatus, message string) {
	for i := range r.steps {
		if r.steps[i].Type == stepType {
			r.steps[i].Status = status
			r.steps[i].Message = r.Sanitize(message)
			r.steps[i].EndedAt = time.Now().UTC()
			r.logs = append(r.logs, time.Now().UTC().Format(time.RFC3339)+" "+r.steps[i].Name+": "+r.steps[i].Message)
			r.emit(r.steps[i])
			return
		}
	}
}

func (r *runner) emit(step Step) {
	if r.progress != nil {
		r.progress(step)
	}
}

func (r *runner) installHysteria(ctx context.Context, conn *ssh.Client) error {
	r.start(StepTypeInstallDetect)
	err := r.Client.InstallHysteria(ctx, conn)
	if err != nil {
		r.fail(StepTypeInstallDetect, err)
		return r.SafeError(err)
	}
	r.ok(StepTypeInstallDetect, "Проверенный бинарник Hysteria2 установлен.")
	return nil
}
func (r *runner) writeConfig(ctx context.Context, conn *ssh.Client, obfsPassword, statsSecret string) (string, error) {
	r.start(StepTypeWriteConfig)
	value, err := r.writeConfiguration(ctx, conn, obfsPassword, statsSecret)
	if err != nil {
		r.fail(StepTypeWriteConfig, err)
		return "", r.SafeError(err)
	}
	r.ok(StepTypeWriteConfig, "Конфигурация Hysteria2 записана.")
	return value, nil
}
func (r *runner) installAgent(ctx context.Context, conn *ssh.Client, nodeID util.UUID, installationID util.UUID, agentType string, serviceName string, statsSecret string, certs agentprovisioning.MTLSFiles) error {
	r.start(StepTypeInstallAgent)
	err := r.installAgentCommand(ctx, conn, nodeID, installationID, agentType, serviceName, statsSecret, certs)
	if err != nil {
		r.fail(StepTypeInstallAgent, err)
		return r.SafeError(err)
	}
	r.ok(StepTypeInstallAgent, "The management agent is installed and running.")
	return nil
}
func (r *runner) startService(ctx context.Context, conn *ssh.Client, serviceName string) error {
	r.start(StepTypeStartService)
	err := r.Client.StartService(ctx, conn, serviceName)
	if err != nil {
		r.fail(StepTypeStartService, err)
		return r.SafeError(err)
	}
	r.ok(StepTypeStartService, "Сервис Hysteria2 запущен.")
	return nil
}
func (r *runner) verify(ctx context.Context, conn *ssh.Client, serviceName string) error {
	r.start(StepTypeVerify)
	err := r.Client.CheckService(ctx, conn, serviceName, r.Input.TrafficStatsEnabled, r.Input.TrafficStatsListen)
	if err == nil && r.Input.ManagedCertificate {
		err = r.Client.CheckManagedCertificate(ctx, conn, r.Input.PublicDomain)
	}
	if err != nil {
		logs, _ := r.Client.Logs(ctx, conn, serviceName)
		err = fmt.Errorf("%w; recent logs: %s", err, r.Sanitize(logs))
		if r.Input.ACMEEmail == "" && native.MentionsACMEEmail(err.Error()) {
			err = errors.New("Hysteria2 не смогла пройти ACME setup. Укажите ACME email в расширенных настройках и повторите попытку")
		}
		err = r.SafeError(err)
		r.fail(StepTypeVerify, err)
		return r.SafeError(err)
	}
	r.ok(StepTypeVerify, "Сервис активен, конфигурация проверена.")
	return nil
}
