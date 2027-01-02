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
	"laz/internal/server/agent/provisioning"
	agentshoes "laz/internal/server/agent/shoes"
	"laz/internal/server/agent/updates"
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
	updates             *updates.Service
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
	shoesInstall        *agentshoes.Installer
	masqueInstall       *agentmasque.Installer
	events              *eventsvc.Bus
	operations          workqueue.OperationJournal
	hysteriaAgent       *agenthysteria.Hub
	shoesAgent          *agentshoes.Hub
	masqueAgent         *agentmasque.Hub
	amneziaAgent        *agentamnezia.Hub
	worker              *workqueue.Worker
	firewallTransit     *workqueue.FirewallTransitMonitor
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
	ShoesReleaseBase  string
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
	cfg.AgentDownloadBase = (updates.Source{Base: cfg.AgentDownloadBase}).AgentBase(cfg.SystemInfo.Version)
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
	shoesAgent := agentshoes.NewHub(st, transport)
	masqueAgent := agentmasque.NewHub(st, transport)
	amneziaAgent := agentamnezia.NewHub(st, "amneziawg", transport)
	eventBus := eventsvc.New(eventStore)
	operations, ok := completer.(workqueue.OperationJournal)
	if !ok {
		return nil, errors.New("server operation journal is required")
	}
	if journal, ok := completer.(interface {
		SetConfigurationStore(workqueue.ConfigurationStore)
	}); ok {
		if source, ok := st.(workqueue.ConfigurationStore); ok {
			journal.SetConfigurationStore(source)
		}
	}
	recipients := func(profiles []model.AdminIdentityProfile) []util.UUID {
		var ids []util.UUID
		for _, admin := range profiles {
			principal := adminauthsvc.Principal{Permissions: adminauthsvc.PermissionsForRole(adminauthsvc.Role(admin.Profile.Role))}
			if admin.Identity.Status == model.StatusActive && admin.Profile.Status == model.StatusActive && adminauthsvc.HasPermission(principal, adminauthsvc.PermissionAdminRead) {
				ids = append(ids, admin.Identity.ID)
			}
		}
		return ids
	}
	if publisher, ok := completer.(interface{ SetOperationRecipients(func() []util.UUID) }); ok {
		publisher.SetOperationRecipients(func() []util.UUID { return recipients(st.ListAdminIdentityProfiles()) })
	}
	if publisher, ok := completer.(interface {
		SetReleaseRecipients(func() ([]util.UUID, error))
	}); ok {
		publisher.SetReleaseRecipients(func() ([]util.UUID, error) {
			profiles, err := st.ListAdminIdentityProfilesChecked()
			if err != nil {
				return nil, err
			}
			return recipients(profiles), nil
		})
	}
	nodeInstall := agenthysteria.NewInstaller(st)
	nodeInstall.ReceiptDelivery = receiptDelivery(cfg.PublicBaseURL, cfg.SecretKey)
	nodeInstall.ConfirmConfiguration = (agenthysteria.SettingsOperation{Store: st, Hub: hysteriaAgent}).ConfirmConfiguration
	awgInstall := agentamnezia.NewInstaller(st)
	shoesInstall := agentshoes.NewInstaller(st)
	if cfg.ShoesReleaseBase != "" {
		shoesInstall.ReleaseBase = cfg.ShoesReleaseBase
	}
	shoesInstall.Hub = shoesAgent
	masqueInstall := agentmasque.NewInstaller(st)
	shoesInstall.ConfirmConfiguration = (agentshoes.SettingsOperation{Store: st, Hub: shoesAgent}).ConfirmInstalled
	masqueInstall.ConfirmConfiguration = (agentmasque.SettingsOperation{Store: st, Hub: masqueAgent}).ConfirmInstalled
	connectionService.SetTransport(transport)
	worker, err := workqueue.New(transport, completer, transportstore.ServerActorID, slog.Default())
	if err != nil {
		return nil, err
	}
	cascadeService := &agentcascade.Service{ApplyShoes: (agentshoes.SettingsOperation{Store: st, Hub: shoesAgent}).ApplyCascade, Store: st, Connections: connectionService, DownloadBase: cfg.AgentDownloadBase}
	resources, ok := completer.(interface {
		ReserveOperationNodes(context.Context, util.UUID, []util.UUID) error
	})
	if !ok {
		return nil, errors.New("operation resource reservation is required")
	}
	cascadeService.ReserveNodes = func(ctx context.Context, id util.UUID, nodes []util.UUID) error {
		if err := resources.ReserveOperationNodes(ctx, id, nodes); err != nil {
			return err
		}
		if worker.Markers != nil {
			return worker.Markers.ClaimReservedParticipants(ctx)
		}
		return nil
	}
	cascadeHandler := workqueue.CascadeHandler{Runtime: cascadeService}
	for _, step := range workqueue.CascadeReinstallSteps {
		worker.Register(step, workqueue.CascadeReinstallationHandler{Runtime: cascadeService})
	}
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
		case model.NodeTypeNativeShoes:
			return shoesAgent.RefreshAuthApplied(ctx, nodeID, userID)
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
	agentSettingsHandler := workqueue.AgentSettingsHandler{Store: st, Queue: transport, Journal: settingsJournal, Requesters: map[model.NodeType]agentcommon.AgentSettingsRequester{model.NodeTypeNativeHy2: hysteriaAgent, model.NodeTypeNativeAmneziaWG: amneziaAgent, model.NodeTypeNativeShoes: shoesAgent, model.NodeTypeNativeMasque: masqueAgent}}
	worker.Register(workqueue.ApplyAgentSettings, agentSettingsHandler)
	for _, step := range agentshoes.InstallSteps {
		worker.Register(step, shoesInstall)
	}
	for _, step := range agentmasque.InstallSteps {
		worker.Register(step, masqueInstall)
	}
	worker.Register("hysteria.install.bootstrap", workqueue.BootstrapHandlerFunc(nodeInstall.HandleBootstrap))
	worker.Register("awg.install.bootstrap", workqueue.BootstrapHandlerFunc(awgInstall.HandleBootstrap))
	worker.Register("shoes.install.bootstrap", workqueue.BootstrapHandlerFunc(shoesInstall.HandleBootstrap))
	worker.Register("masque.install.bootstrap", workqueue.BootstrapHandlerFunc(masqueInstall.HandleBootstrap))
	controlHubs := map[string]agentcommon.RuntimeRequester{"hysteria": hysteriaAgent, "amnezia": amneziaAgent, "masque": masqueAgent, "shoes": shoesAgent}
	agentExchange := func(ctx context.Context, profile string, node, installation util.UUID) error {
		instance, err := st.GetActiveNodeInstance(node)
		if err != nil {
			return err
		}
		active, err := st.GetActiveAgentInstallation(instance.ID)
		if err != nil {
			return err
		}
		hub := controlHubs[profile]
		if active.ID != installation || hub == nil {
			return errors.New("agent installation does not match the VPS")
		}
		return agentcommon.VerifyManagementExchange(ctx, hub, node, installation)
	}
	worker.Register(workqueue.InstallSystem, workqueue.InstallSystemHandler{Trust: st, AgentExchange: agentExchange})
	worker.Register(workqueue.InstallFirewall, workqueue.InstallSystemHandler{Trust: st, AgentExchange: agentExchange})
	releaseService := &updates.Service{AgentExchange: agentExchange, ReleaseCompleted: make(chan struct{}, 1), Store: st, Source: updates.Source{Base: cfg.AgentDownloadBase}, ServerVersion: cfg.SystemInfo.Version, ConfirmShoes: shoesInstall.ConfirmConfiguration, ConfirmMasque: masqueInstall.ConfirmConfiguration, ConfirmHysteria: (agenthysteria.SettingsOperation{Store: st, Hub: hysteriaAgent}).ConfirmInstalled, ConfirmAmnezia: (agentamnezia.SettingsOperation{Store: st, Hub: amneziaAgent}).ConfirmInstalled}
	releaseService.Catalog, _ = completer.(updates.CatalogStore)
	releaseJournal, _ := completer.(provisioning.ActionRecorder)
	for _, step := range []string{workqueue.ReleaseAdmission, workqueue.ReleaseNotStarted, workqueue.ReleaseResume, workqueue.ReleaseFirewall, workqueue.ReleaseLaunch, workqueue.ReleaseObserve, workqueue.ReleaseConfirm, workqueue.ReleaseAck} {
		worker.Register(step, workqueue.ReleaseUpdateHandler{Service: releaseService, Journal: releaseJournal, Operations: operations})
	}
	markerJournal, ok := completer.(workqueue.MarkerJournal)
	if !ok {
		return nil, errors.New("operation marker journal is required")
	}
	worker.Markers = &workqueue.RemoteMarkers{Journal: markerJournal, Store: st, ReleaseCompleted: func() {
		select {
		case releaseService.ReleaseCompleted <- struct{}{}:
		default:
		}
	}}
	worker.Register(workqueue.FinishOperationMarker, worker.Markers)
	worker.Reconcile = agentSettingsHandler.Reconcile
	worker.Problems = problemStore
	hysteriaInstallHandler := agenthysteria.HysteriaInstallHandler{Installer: nodeInstall}
	firewallTransit := &workqueue.FirewallTransitMonitor{Journal: operations, Nodes: func() []model.Node { return st.ListNodes() },
		GetNode: func(id util.UUID) (model.Node, error) { return st.GetNode(id) }, Logger: slog.Default(),
		Checks: map[model.NodeType]workqueue.FirewallTransitCheck{
			model.NodeTypeNativeAmneziaWG: (agentamnezia.SettingsOperation{Store: st, Hub: amneziaAgent}).ReconcileUFWTransit,
			model.NodeTypeNativeMasque:    (agentmasque.SettingsOperation{Store: st, Hub: masqueAgent}).ReconcileUFWTransit,
		}}
	worker.Register(workqueue.FirewallTransitReconcile, firewallTransit)
	updateSettings := workqueue.NewSettingsUpdateHandler(agentshoes.SettingsOperation{Store: st, Hub: shoesAgent}, agenthysteria.SettingsOperation{Store: st, Hub: hysteriaAgent}, agentamnezia.SettingsOperation{Store: st, Hub: amneziaAgent}, agentmasque.SettingsOperation{Store: st, Hub: masqueAgent, CertificateFirewall: masqueInstall.PrepareCertificateFirewall, Certificate: masqueInstall.EnsureCertificate})
	updateSettings.PrepareRelated = cascadeService.PrepareSettings
	updateSettings.RelatedStep = cascadeService.RelatedSettings
	updateSettings.RelatedRecovery = cascadeService.RelatedSettingsRecovery
	updateSettings.GroupRecovery = cascadeService.SettingsGroup
	agentnetwork.Bind(&updateSettings, ddns.New(st), map[model.NodeType]agentcommon.RuntimeRequester{model.NodeTypeNativeHy2: hysteriaAgent, model.NodeTypeNativeAmneziaWG: amneziaAgent, model.NodeTypeNativeShoes: shoesAgent, model.NodeTypeNativeMasque: masqueAgent})
	settingsCheck := &preflight.Service{Store: st, PrepareNetwork: updateSettings.Prepare, Inspect: func(ctx context.Context, id util.UUID, kind model.NodeType) error {
		requester := map[model.NodeType]agentcommon.RuntimeRequester{model.NodeTypeNativeHy2: hysteriaAgent, model.NodeTypeNativeAmneziaWG: amneziaAgent, model.NodeTypeNativeShoes: shoesAgent, model.NodeTypeNativeMasque: masqueAgent}[kind]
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
	restart := workqueue.NewRestartHandler(map[model.NodeType]agentcommon.RuntimeRequester{model.NodeTypeNativeHy2: hysteriaAgent, model.NodeTypeNativeAmneziaWG: amneziaAgent, model.NodeTypeNativeShoes: shoesAgent, model.NodeTypeNativeMasque: masqueAgent})
	worker.Register(workqueue.RestartVPN, workqueue.RestartHandler(func(ctx context.Context, p workqueue.RestartPayload) (string, error) {
		if p.Command == agentshoes.UpdateFork {
			return shoesInstall.Upgrade(ctx, p)
		}
		return restart(ctx, p)
	}))
	for _, typ := range workqueue.SettingsSteps {
		worker.Register(typ, updateSettings)
	}
	for _, typ := range agentamnezia.AWGSteps {
		worker.Register(typ, agentamnezia.AWGInstallHandler{
			Installer: awgInstall,
			ApplySettings: func(ctx context.Context, requestID util.UUID, state agentamnezia.AWGState) (string, error) {
				p := workqueue.SettingsUpdate{FirewallPrepared: true, NodeID: state.Identity.NodeID, Amnezia: &state.Config}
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
		agenthysteria.StepTypeUFWCertificate,
		agenthysteria.StepTypeUFWRules,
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
	hysteriaUninstallHandler := agenthysteria.HysteriaUninstallHandler{Uninstaller: nodeInstall, CheckRemoval: cascadeService.CheckRemoval, FinishRemoval: cascadeService.FinishRemoval}
	if st != nil {
		hysteriaUninstallHandler.ReleaseDDNS = st.ReleaseUnregisteredDDNS
	}
	worker.Register(agenthysteria.TypeHysteriaUninstallCleanup, hysteriaUninstallHandler)
	worker.Register(agenthysteria.StepTypeUninstallAdopt, hysteriaUninstallHandler)
	worker.RegisterReinstallation(workqueue.ReinstallationHandler{Store: st, Cascade: cascadeService, CascadePlans: cascadeService.ReinstallationPlans, Cleanup: func(ctx context.Context, target workqueue.InstallationCleanupTarget) error {
		state, err := agenthysteria.PrepareInstallationCleanup(target)
		if err != nil {
			return err
		}
		return nodeInstall.ExecuteHysteriaUninstallStep(ctx, agenthysteria.StepTypeUninstallCleanup, state)
	}})
	server := &Server{
		updates:           releaseService,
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
		shoesInstall:      shoesInstall,
		masqueInstall:     masqueInstall,
		events:            eventBus,
		operations:        operations,
		hysteriaAgent:     hysteriaAgent,
		shoesAgent:        shoesAgent,
		masqueAgent:       masqueAgent,
		amneziaAgent:      amneziaAgent,
		worker:            worker,
		firewallTransit:   firewallTransit,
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
		if s.updates != nil && s.updates.Catalog != nil {
			wg.Add(1)
			go func() { defer wg.Done(); s.updates.RunCatalog(ctx) }()
		}
		if s.availability != nil {
			wg.Add(1)
			go func() { defer wg.Done(); s.availability.Run(ctx) }()
		}
		if s.firewallTransit != nil {
			wg.Add(1)
			go func() { defer wg.Done(); s.firewallTransit.Run(ctx) }()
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

func (s *Server) ShoesAgent() *agentshoes.Hub   { return s.shoesAgent }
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
	s.shoesInstall.SetAgentServerCertPEM(pem)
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
