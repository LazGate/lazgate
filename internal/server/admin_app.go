package server

import (
	"net/http"

	agentcommon "laz/internal/server/agent/common"
	"laz/internal/server/common/model"
	"laz/internal/server/common/notifications"

	dashboard "laz/internal/server/admin"
	adminapp "laz/internal/server/admin/web"
	webui "laz/internal/server/common/web"
)

func (s *Server) AdminApp() *adminapp.App {
	notificationStore, _ := s.problems.(notifications.Store)
	return adminapp.New(adminapp.Config{
		Updates:                s.updates,
		Lifecycle:              s.lifecycle,
		SettingsCheck:          s.settingsCheck,
		Notifications:          notificationStore,
		Problems:               s.problems,
		Availability:           s.availability,
		Tasks:                  s.tasks,
		SystemInfo:             s.systemInfo,
		ApplicationSettings:    s.applicationSettings,
		Store:                  s.store,
		Transport:              s.transport,
		Users:                  s.users,
		Connections:            s.connections,
		NodeInstall:            s.nodeInstall,
		AWGInstall:             s.awgInstall,
		ShoesInstall:           s.shoesInstall,
		MasqueInstall:          s.masqueInstall,
		Events:                 s.events,
		Operations:             s.operations,
		RunDiagnostic:          (agentcommon.Diagnostics{model.NodeTypeNativeHy2: s.hysteriaAgent, model.NodeTypeNativeAmneziaWG: s.amneziaAgent, model.NodeTypeNativeShoes: s.shoesAgent, model.NodeTypeNativeMasque: s.masqueAgent}).Run,
		Audit:                  s.audit,
		Dashboard:              dashboard.NewDashboard(s.store),
		AdminAuth:              s.adminAuth,
		WebPrefix:              s.webPrefix,
		AppName:                s.appName,
		WebAssets:              webui.Assets(s.webPrefix+"/assets/vue/", "admin.js", "auth.js"),
		AuthMiddleware:         func(next http.Handler) http.Handler { return adminapp.RequireAuth(s.adminAuth, next) },
		GetOrCreatePortalToken: s.clientTokens.GetOrCreatePortal,
		AbsoluteURL:            webui.ClientURL(s.publicBaseURL),
		PublicBaseURL:          s.publicBaseURL,
		AgentGRPCTarget:        s.agentGRPCTarget,
		AgentDownloadBase:      s.agentDownloadBase,
		RateLimits:             s.rateLimits,
	})
}
