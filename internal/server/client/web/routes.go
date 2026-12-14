package web

import (
	"github.com/go-chi/chi/v5"
)

func (a *App) Mount(router chi.Router) {
	router.Handle("/assets/*", a.connectAssets)

	router.Route("/api/v1", func(r chi.Router) {
		r.Use(a.sameOriginGuard)
		r.With(a.rateLimits.LimitByIP(a.rateLimits.ConnectPerMinute)).Get("/representations/{connection}/{representation}/download", a.representationDownload)
		r.With(a.rateLimits.LimitByIP(a.rateLimits.ConnectPerMinute)).Get("/session/representations/{connection}/{representation}/download", a.representationDownload)
		r.With(a.rateLimits.LimitByIP(a.rateLimits.ConnectPerMinute)).Post("/representation", a.representation)
		r.With(a.rateLimits.LimitByIP(a.rateLimits.ConnectPerMinute)).Post("/session/representation", a.representation)
		r.With(a.rateLimits.LimitByIP(a.rateLimits.QRPerMinute)).Post("/representation/qr", a.representation)
		r.With(a.rateLimits.LimitByIP(a.rateLimits.QRPerMinute)).Post("/session/representation/qr", a.representation)
		r.With(a.rateLimits.LimitByIP(a.rateLimits.VerifyPerMinute)).HandleFunc("/configs", a.configs)
		r.With(a.rateLimits.LimitByIP(a.rateLimits.PasswordSetupPerMinute)).HandleFunc("/password/setup", a.setupPassword)
		r.With(a.rateLimits.LimitByIP(a.rateLimits.UserLoginPerMinute)).HandleFunc("/login", a.login)
		r.With(a.rateLimits.LimitByIP(a.rateLimits.UserLoginPerMinute)).HandleFunc("/auth/refresh", a.refresh)
		r.With(a.rateLimits.LimitByIP(a.rateLimits.RecoveryPerMinute)).HandleFunc("/recover", a.recover)
		r.HandleFunc("/logout", a.logout)
		r.Get("/session/traffic", a.sessionTraffic)
		r.HandleFunc("/session/configs", a.sessionConfigs)
		r.HandleFunc("/session/preferences", a.userPreferences)
		r.With(a.rateLimits.LimitByIP(a.rateLimits.MutationsPerMinute)).HandleFunc("/session/connections", a.sessionConnections)
		r.With(a.rateLimits.LimitByIP(a.rateLimits.RecoveryPerMinute)).HandleFunc("/session/recovery-code", a.sessionRecoveryCode)
		r.HandleFunc("/events", a.eventsStream)
	})
	pages := router.With(a.rateLimits.LimitByIP(a.rateLimits.ConnectPerMinute))
	pages.HandleFunc("/", a.connectPage)
	pages.HandleFunc("/{token}", a.connectPage)
}
