package web

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	transportstore "laz/internal/common/queue"
	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	adminauthsvc "laz/internal/server/admin"
	agentamnezia "laz/internal/server/agent/amnezia"
	agenthysteria "laz/internal/server/agent/hysteria"
	agentmasque "laz/internal/server/agent/masque"
	workqueue "laz/internal/server/agent/operations"
	"laz/internal/server/agent/preflight"
	agentshoes "laz/internal/server/agent/shoes"
	"laz/internal/server/agent/updates"
	auditsvc "laz/internal/server/common/audit"
	"laz/internal/server/common/availability"
	"laz/internal/server/common/connections"
	"laz/internal/server/common/ddns"
	eventsvc "laz/internal/server/common/events"
	"laz/internal/server/common/model"
	"laz/internal/server/common/notifications"
	"laz/internal/server/common/problems"
	appsettings "laz/internal/server/common/settings"
	"laz/internal/server/common/tasks"
	"laz/internal/server/common/web/ratelimit"
)

type PortalTokenIssuer func(userID util.UUID, expiresAt time.Time) (accesstoken.Token, model.UserPortalToken, error)
type AbsoluteURL func(r *http.Request, path string) string

type Config struct {
	Updates                *updates.Service
	Lifecycle              *workqueue.Lifecycle
	SettingsCheck          *preflight.Service
	Notifications          notifications.Store
	Availability           *availability.Service
	Problems               problems.Store
	Tasks                  *tasks.Registry
	SystemInfo             adminauthsvc.SystemInfo
	ApplicationSettings    *appsettings.Service
	RunDiagnostic          func(context.Context, model.Node, string) (string, error)
	Operations             workqueue.OperationJournal
	Store                  Store
	Transport              transportstore.Store
	Users                  *adminauthsvc.Users
	Connections            *connections.Service
	NodeInstall            *agenthysteria.Installer
	AWGInstall             *agentamnezia.Installer
	ShoesInstall           *agentshoes.Installer
	MasqueInstall          *agentmasque.Installer
	Events                 *eventsvc.Bus
	Dashboard              *adminauthsvc.Dashboard
	Audit                  *auditsvc.Recorder
	AdminAuth              *adminauthsvc.Authenticator
	WebPrefix              string
	AppName                string
	WebAssets              http.Handler
	AuthMiddleware         func(http.Handler) http.Handler
	GetOrCreatePortalToken PortalTokenIssuer
	AbsoluteURL            AbsoluteURL
	PublicBaseURL          string
	AgentGRPCTarget        string
	AgentDownloadBase      string
	RateLimits             ratelimit.Config
}

type App struct {
	updates                *updates.Service
	installAdmissions      installationAdmissions
	lifecycle              *workqueue.Lifecycle
	settingsCheck          *preflight.Service
	ddns                   *ddns.Service
	notifications          notifications.Store
	availability           *availability.Service
	problems               problems.Store
	systemInfo             adminauthsvc.SystemInfo
	tasks                  *tasks.Registry
	applicationSettings    *appsettings.Service
	runDiagnostic          func(context.Context, model.Node, string) (string, error)
	nodeOperationMu        sync.Mutex
	operations             workqueue.OperationJournal
	store                  Store
	transport              transportstore.Store
	users                  *adminauthsvc.Users
	connections            *connections.Service
	nodeInstall            *agenthysteria.Installer
	awgInstall             *agentamnezia.Installer
	shoesInstall           *agentshoes.Installer
	masqueInstall          *agentmasque.Installer
	events                 *eventsvc.Bus
	dashboard              *adminauthsvc.Dashboard
	audit                  *auditsvc.Recorder
	adminAuth              *adminauthsvc.Authenticator
	webPrefix              string
	appName                string
	webAssets              http.Handler
	authMiddleware         func(http.Handler) http.Handler
	getOrCreatePortalToken PortalTokenIssuer
	absoluteURL            AbsoluteURL
	publicBaseURL          string
	agentGRPCTarget        string
	agentDownloadBase      string
	rateLimits             ratelimit.Config
}

func New(config Config) *App {
	app := &App{
		updates:                config.Updates,
		lifecycle:              config.Lifecycle,
		settingsCheck:          config.SettingsCheck,
		ddns:                   ddns.New(config.Store),
		notifications:          config.Notifications,
		availability:           config.Availability,
		problems:               config.Problems,
		tasks:                  config.Tasks,
		systemInfo:             config.SystemInfo,
		applicationSettings:    config.ApplicationSettings,
		runDiagnostic:          config.RunDiagnostic,
		operations:             config.Operations,
		store:                  config.Store,
		transport:              config.Transport,
		users:                  config.Users,
		connections:            config.Connections,
		nodeInstall:            config.NodeInstall,
		awgInstall:             config.AWGInstall,
		shoesInstall:           config.ShoesInstall,
		masqueInstall:          config.MasqueInstall,
		events:                 config.Events,
		dashboard:              config.Dashboard,
		audit:                  config.Audit,
		adminAuth:              config.AdminAuth,
		webPrefix:              config.WebPrefix,
		appName:                config.AppName,
		webAssets:              config.WebAssets,
		authMiddleware:         config.AuthMiddleware,
		getOrCreatePortalToken: config.GetOrCreatePortalToken,
		absoluteURL:            config.AbsoluteURL,
		publicBaseURL:          strings.TrimRight(strings.TrimSpace(config.PublicBaseURL), "/"),
		agentGRPCTarget:        config.AgentGRPCTarget,
		agentDownloadBase:      config.AgentDownloadBase,
		rateLimits:             config.RateLimits.Normalize(),
	}
	if invite, created, err := adminauthsvc.EnsureBootstrapOwnerInvite(app.store, func(role model.AdminRole, ttl time.Duration, note string, invitedByID util.UUID, invitedByLogin string) (adminauthsvc.BootstrapInvite, error) {
		createdInvite, err := adminauthsvc.CreateAdminInvite(app.store, role, ttl, note, invitedByID, invitedByLogin)
		if err != nil {
			return adminauthsvc.BootstrapInvite{}, err
		}
		return adminauthsvc.BootstrapInvite{ID: createdInvite.Invite.ID, URL: app.adminInviteURL(createdInvite.Token), Code: createdInvite.Code, ExpiresAt: createdInvite.Invite.ExpiresAt}, nil
	}); err != nil {
		slog.Error("failed to prepare bootstrap owner invitation")
	} else if created {
		adminauthsvc.LogBootstrapOwnerInvite(invite, nil)
	}
	return app
}
