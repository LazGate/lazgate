package server

import (
	clientapp "laz/internal/server/client/web"
	webui "laz/internal/server/common/web"
)

func (s *Server) ClientApp() *clientapp.App {
	return clientapp.New(clientapp.Config{
		Store:               s.store,
		ClientSelfService:   s.clientSelfService,
		Events:              s.events,
		AbsoluteURL:         webui.ClientURL(s.publicBaseURL),
		ConnectAssets:       webui.Assets("/assets/vue/", "client.js"),
		Secret:              s.secretKey,
		RateLimits:          s.rateLimits,
		ApplicationSettings: s.applicationSettings,
		AppName:             s.appName,
	})
}
