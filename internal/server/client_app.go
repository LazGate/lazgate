package server

import (
	clientapp "laz/internal/server/client/web"
	webui "laz/internal/server/common/web"
)

func (s *Server) ClientApp() *clientapp.App {
	return clientapp.New(clientapp.Config{
		Store:                        s.store,
		ClientSelfService:            s.clientSelfService,
		Events:                       s.events,
		Subscriptions:                s.subscriptions,
		GetOrCreateSubscriptionToken: s.clientTokens.GetOrCreateSubscription,
		AbsoluteURL:                  webui.AbsoluteURL(s.publicBaseURL),
		ConnectAssets:                webui.Assets("/connect-assets/vue/"),
		Secret:                       s.secretKey,
		RateLimits:                   s.rateLimits,
		ApplicationSettings:          s.applicationSettings,
		AppName:                      s.appName,
	})
}
