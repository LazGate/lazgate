package server

import (
	"context"
	"errors"
	agentcascade "laz/internal/server/agent/cascade"
	"laz/internal/server/agent/enrollment"
	"laz/internal/server/common/availability"
	"laz/internal/server/common/availability/globalping"
	"log/slog"
	"strings"
	"sync"

	transportstore "laz/internal/common/queue"
	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	adminauthsvc "laz/internal/server/admin"
	agentamnezia "laz/internal/server/agent/amnezia"
	agentcommon "laz/internal/server/agent/common"
	agenthysteria "laz/internal/server/agent/hysteria"
	agentmasque "laz/internal/server/agent/masque"
	agentnetwork "laz/internal/server/agent/network"
	workqueue "laz/internal/server/agent/operations"
	"laz/internal/server/agent/preflight"
	clientselfservice "laz/internal/server/client"
	auditsvc "laz/internal/server/common/audit"
	"laz/internal/server/common/connections"
	"laz/internal/server/common/ddns"
	eventsvc "laz/internal/server/common/events"
	"laz/internal/server/common/model"
	"laz/internal/server/common/problems"
	appsettings "laz/internal/server/common/settings"
	"laz/internal/server/common/tasks"
	clienttokens "laz/internal/server/common/tokens"
	"laz/internal/server/common/web/ratelimit"
)

type Server struct {
	lifecycle           *workqueue.Lifecycle
	settingsCheck       *preflight.Service
	availability        *availability.Service
	availabilityStore   availability.Store
	tasks               *tasks.Registry
	problems            problems.Store
	systemInfo          adminauthsvc.SystemInfo
	applicationSettings *appsettings.Service
	store               Store
	transport           transportstore.Store
	users               *adminauthsvc.Users
	connections         *connections.Service
	audit               *auditsvc.Recorder
	clientSelfService   *clientselfservice.Service
	clientTokens        *clienttokens.Service
	nodeInstall         *agenthysteria.Installer
	awgInstall          *agentamnezia.Installer
	masqueInstall       *agentmasque.Installer
	events              *eventsvc.Bus
	operations          workqueue.OperationJournal
	hysteriaAgent       *agenthysteria.Hub
	masqueAgent         *agentmasque.Hub
	amneziaAgent        *agentamnezia.Hub
	worker              *workqueue.Worker
	adminAuth           *adminauthsvc.Authenticator
	publicBaseURL       string
	agentGRPCTarget     string
	agentDownloadBase   string
	webPrefix           string
	appName             string
	blankPageHTML       string
	secretKey           string
	rateLimits          ratelimit.Config
}

type Config struct {
	SystemInfo        adminauthsvc.SystemInfo
	PublicBaseURL     string
	WebPrefix         string
	AgentGRPCTarget   string
	AgentDownloadBase string
	SecretKey         string
}
type Dependencies struct {
	Tasks     *tasks.Registry
	Store     Store
	Transport transportstore.Store
	Events    eventsvc.Store
	Completer workqueue.Completer
}

func New(cfg Config, deps Dependencies) (*Server, error) {
	st, transport, eventStore, completer := deps.Store, deps.Transport, deps.Events, deps.Completer
	if transport == nil {
		return nil, errors.New("server transport store is required")
	}
	if eventStore == nil {
		return nil, errors.New("server event store is required")
	}
	if completer == nil {
		return nil, errors.New("server worker completer is required")
	}
	connectionService := connections.New(st, enrollment.Adapters(st, func() (string, error) {
		token, err := accesstoken.New()
		if err != nil {
			return "", err
		}
		return token.String(), nil
	}))
	hysteriaAgent := agenthysteria.NewHub(st, "hysteria2", transport)
	problemStore, _ := eventStore.(problems.Store)
	masqueAgent := agentmasque.NewHub(st, transport)
	amneziaAgent := agentamnezia.NewHub(st, "amneziawg", transport)
	eventBus := eventsvc.New(eventStore)
	operations, ok := completer.(workqueue.OperationJournal)
	if !ok {
		return nil, errors.New("server operation journal is required")
	}
	if publisher, ok := completer.(interface{ SetOperationRecipients(func() []util.UUID) }); ok {
		publisher.SetOperationRecipients(func() []util.UUID {
			var recipients []util.UUID
			for _, admin := range st.ListAdminIdentityProfiles() {
				principal := adminauthsvc.Principal{Permissions: adminauthsvc.PermissionsForRole(adminauthsvc.Role(admin.Profile.Role))}
				if admin.Identity.Status == model.StatusActive && admin.Profile.Status == model.StatusActive && adminauthsvc.HasPermission(principal, adminauthsvc.PermissionAdminRead) {
					recipients = append(recipients, admin.Identity.ID)
				}
			}
			return recipients
		})
	}
	nodeInstall := agenthysteria.NewInstaller(st)
	awgInstall := agentamnezia.NewInstaller(st)
	masqueInstall := agentmasque.NewInstaller(st)
	masqueInstall.ConfirmConfiguration = (agentmasque.SettingsOperation{Store: st, Hub: masqueAgent}).ConfirmInstalled
	connectionService.SetTransport(transport)
	worker, err := workqueue.New(transport, completer, transportstore.ServerActorID, slog.Default())
	if err != nil {
		return nil, err
	}
	cascadeService := &agentcascade.Service{Store: st, Connections: connectionService, DownloadBase: cfg.AgentDownloadBase}
	resources, ok := completer.(interface {
		ReserveOperationNodes(context.Context, util.UUID, []util.UUID) error
	})
	if !ok {
		return nil, errors.New("operation resource reservation is required")
	}
	cascadeService.ReserveNodes = resources.ReserveOperationNodes
	cascadeHandler := workqueue.CascadeHandler{Runtime: cascadeService}
	for _, step := range workqueue.CascadeSteps {
		worker.Register(step, cascadeHandler)
	}
	worker.Register(workqueue.TypeNodeAuthRefresh, workqueue.AuthRefreshHandler{Store: st, Refresher: workqueue.AuthRefresherFunc(func(ctx context.Context, nodeID util.UUID, userID util.UUID) (int64, error) {
		node, err := st.GetNode(nodeID)
		if err != nil {
			return 0, err
		}
		switch node.Type {
		case model.NodeTypeNativeHy2:
			return hysteriaAgent.RefreshAuthApplied(ctx, nodeID, userID)
		case model.NodeTypeNativeMasque:
			return masqueAgent.RefreshAuthApplied(ctx, nodeID, userID)
		case model.NodeTypeNativeAmneziaWG:
			return amneziaAgent.RefreshAuthApplied(ctx, nodeID, userID)
		default:
			return 0, connections.ErrUnsupportedNodeType
		}
	})})
	settingsJournal, ok := completer.(workqueue.AgentSettingsJournal)
	if !ok {
		return nil, errors.New("agent settings operation journal is required")
	}
	agentSettingsHandler := workqueue.AgentSettingsHandler{Store: st, Queue: transport, Journal: settingsJournal, Requesters: map[model.NodeType]agentcommon.AgentSettingsRequester{model.NodeTypeNativeHy2: hysteriaAgent, model.NodeTypeNativeAmneziaWG: amneziaAgent, model.NodeTypeNativeMasque: masqueAgent}}
	worker.Register(workqueue.ApplyAgentSettings, agentSettingsHandler)
	for _, step := range agentmasque.InstallSteps {
		worker.Register(step, masqueInstall)
	}
	worker.Register("hysteria.install.bootstrap", workqueue.BootstrapHandlerFunc(nodeInstall.HandleBootstrap))
	worker.Register("awg.install.bootstrap", workqueue.BootstrapHandlerFunc(awgInstall.HandleBootstrap))
	worker.Register("masque.install.bootstrap", workqueue.BootstrapHandlerFunc(masqueInstall.HandleBootstrap))
	worker.Register(workqueue.InstallSystem, workqueue.InstallSystemHandler{Trust: st})
	worker.Reconcile = agentSettingsHandler.Reconcile
	worker.Problems = problemStore
	hysteriaInstallHandler := agenthysteria.HysteriaInstallHandler{Installer: nodeInstall}
	updateSettings := workqueue.NewSettingsUpdateHandler(agenthysteria.SettingsOperation{Store: st, Hub: hysteriaAgent}, agentamnezia.SettingsOperation{Store: st, Hub: amneziaAgent}, agentmasque.SettingsOperation{Store: st, Hub: masqueAgent, Certificate: masqueInstall.EnsureCertificate})
	updateSettings.PrepareRelated = cascadeService.PrepareSettings
	updateSettings.RelatedStep = cascadeService.RelatedSettings
	agentnetwork.Bind(&updateSettings, ddns.New(st), map[model.NodeType]agentcommon.RuntimeRequester{model.NodeTypeNativeHy2: hysteriaAgent, model.NodeTypeNativeAmneziaWG: amneziaAgent, model.NodeTypeNativeMasque: masqueAgent})
	settingsCheck := &preflight.Service{Store: st, PrepareNetwork: updateSettings.Prepare, Inspect: func(ctx context.Context, id util.UUID, kind model.NodeType) error {
		requester := map[model.NodeType]agentcommon.RuntimeRequester{model.NodeTypeNativeHy2: hysteriaAgent, model.NodeTypeNativeAmneziaWG: amneziaAgent, model.NodeTypeNativeMasque: masqueAgent}[kind]
		if requester == nil {
			return agentcommon.ErrNetworkInspection
		}
		_, err := agentcommon.InspectNetwork(ctx, requester, id, false)
		return err
	}}
	updateSettings.Check = func(ctx context.Context, p workqueue.SettingsUpdate) (string, error) {
		journal, ok := completer.(workqueue.OperationJournal)
		if !ok {
			return "Проверка настроек недоступна", nil
		}
		return settingsCheck.CheckOperation(ctx, p, journal)
	}
	worker.Register(workqueue.RestartVPN, workqueue.NewRestartHandler(map[model.NodeType]agentcommon.RuntimeRequester{model.NodeTypeNativeHy2: hysteriaAgent, model.NodeTypeNativeAmneziaWG: amneziaAgent, model.NodeTypeNativeMasque: masqueAgent}))
	for _, typ := range workqueue.SettingsSteps {
		worker.Register(typ, updateSettings)
	}
	for _, typ := range agentamnezia.AWGSteps {
		worker.Register(typ, agentamnezia.AWGInstallHandler{
			Installer: awgInstall,
			ApplySettings: func(ctx context.Context, requestID util.UUID, state agentamnezia.AWGState) (string, error) {
				p := workqueue.SettingsUpdate{NodeID: state.Identity.NodeID, Amnezia: &state.Config}
				reason, err := updateSettings.Apply(ctx, requestID, p, false)
				if reason != "" || err != nil {
					return reason, err
				}
				return "", st.SetAmneziaWGConfigResult(p.NodeID, state.Config.ConfigVersionMS, util.UUID{})
			},
		})
	}
	for _, typ := range []string{
		agenthysteria.StepTypeConnect,
		agenthysteria.StepTypeCheckSystem,
		agenthysteria.StepTypeCreateUser,
		agenthysteria.StepTypeAddresses,
		agenthysteria.StepTypeDNS,
		agenthysteria.StepTypeDNSWait,
		agenthysteria.StepTypeCertificate,
		agenthysteria.StepTypeInstallDetect,
		agenthysteria.StepTypeWriteConfig,
		agenthysteria.StepTypeInstallAgent,
		agenthysteria.StepTypeStartService,
		agenthysteria.StepTypeVerify,
		agenthysteria.StepTypeRegisterNode,
		agenthysteria.StepTypeWaitAgent,
		agenthysteria.StepTypeDone,
	} {
		worker.Register(typ, hysteriaInstallHandler)
	}
	hysteriaUninstallHandler := agenthysteria.HysteriaUninstallHandler{Uninstaller: nodeInstall}
	worker.Register(agenthysteria.TypeHysteriaUninstallCleanup, hysteriaUninstallHandler)
	worker.Register(agenthysteria.StepTypeUninstallAdopt, hysteriaUninstallHandler)
	server := &Server{
		settingsCheck:     settingsCheck,
		problems:          problemStore,
		tasks:             deps.Tasks,
		systemInfo:        cfg.SystemInfo,
		store:             st,
		transport:         transport,
		users:             adminauthsvc.NewUsers(st, connectionService),
		connections:       connectionService,
		audit:             auditsvc.New(st),
		clientSelfService: clientselfservice.New(st, connectionService),
		clientTokens:      clienttokens.New(st),
		nodeInstall:       nodeInstall,
		awgInstall:        awgInstall,
		masqueInstall:     masqueInstall,
		events:            eventBus,
		operations:        operations,
		hysteriaAgent:     hysteriaAgent,
		masqueAgent:       masqueAgent,
		amneziaAgent:      amneziaAgent,
		worker:            worker,
		publicBaseURL:     strings.TrimRight(cfg.PublicBaseURL, "/"),
		agentGRPCTarget:   strings.TrimSpace(cfg.AgentGRPCTarget),
		agentDownloadBase: strings.TrimRight(strings.TrimSpace(cfg.AgentDownloadBase), "/"),
		webPrefix:         normalizeWebPrefix(cfg.WebPrefix),
		appName:           "laz",
		secretKey:         strings.TrimSpace(cfg.SecretKey),
		rateLimits:        ratelimit.DefaultConfig(),
	}
	canceller, ok := completer.(interface {
		CancelNodeCommands(context.Context, util.UUID) error
	})
	if !ok {
		return nil, errors.New("node command cancellation is required")
	}
	server.configureLifecycle(updateSettings, canceller.CancelNodeCommands)
	server.SetAdminAuth(csrfSecretOrDefault(cfg.SecretKey))
	server.availabilityStore, _ = deps.Events.(availability.Store)
	return server, nil
}

func (s *Server) RunWorkers(ctx context.Context) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		var wg sync.WaitGroup
		if s.availability != nil {
			wg.Add(1)
			go func() { defer wg.Done(); s.availability.Run(ctx) }()
		}
		if s.worker != nil {
			s.worker.Run(ctx)
		}
		wg.Wait()
	}()
	return done
}

func (s *Server) SetRateLimits(config ratelimit.Config) {
	s.rateLimits = config.Normalize()
}

func (s *Server) HysteriaAgent() *agenthysteria.Hub {
	return s.hysteriaAgent
}

func (s *Server) MasqueAgent() *agentmasque.Hub { return s.masqueAgent }

func (s *Server) AmneziaAgent() *agentamnezia.Hub {
	return s.amneziaAgent
}

func (s *Server) AgentInstallationStore() AgentInstallationStore {
	return s.store
}

func (s *Server) SetProvisioningAgentServerCertPEM(pem string) {
	s.nodeInstall.SetAgentServerCertPEM(pem)
	s.awgInstall.SetAgentServerCertPEM(pem)
	s.masqueInstall.SetAgentServerCertPEM(pem)
}

func (s *Server) SetAppName(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "laz"
	}
	s.appName = name
}

func (s *Server) SetBlankPageHTML(html string) {
	s.blankPageHTML = html
}

func (s *Server) ConfigureApplicationSettings() *appsettings.Service {
	s.applicationSettings = appsettings.New(s.store, model.ApplicationSettings{Name: s.appName, BlankPageHTML: s.blankPageHTML})
	if s.availabilityStore != nil {
		s.availability = availability.New(s.availabilityStore, s.applicationSettings, globalping.New(), s.problems, s.publicBaseURL)
	}
	return s.applicationSettings
}

func (s *Server) SetAdminAuth(csrfSecret string) {
	s.adminAuth = adminauthsvc.NewAuthenticator(adminauthsvc.AuthConfig{
		Store:      s.store,
		CookiePath: adminCookiePath(s.webPrefix),
		CSRFSecret: csrfSecretOrDefault(csrfSecret),
	})
}

func normalizeWebPrefix(value string) string {
	value = "/" + strings.Trim(strings.TrimSpace(value), "/")
	if value == "/" {
		return "/admin"
	}
	if strings.HasPrefix(value, "/api/") || strings.HasPrefix(value, "/client/") || strings.HasPrefix(value, "/sub/") || value == "/healthz" || strings.HasPrefix(value, "/assets/") {
		return "/admin"
	}
	return value
}

func adminCookiePath(webPrefix string) string {
	webPrefix = strings.TrimSpace(webPrefix)
	if webPrefix == "" || webPrefix == "/" {
		return "/"
	}
	return "/" + strings.Trim(webPrefix, "/")
}

func csrfSecretOrDefault(secret string) string {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return "laz-admin-csrf-development-secret"
	}
	return secret
}
