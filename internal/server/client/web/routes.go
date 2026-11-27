package web

import (
	"github.com/go-chi/chi/v5"
)

func (a *App) Mount(router chi.Router) {
	router.Handle("/connect-assets/*", a.connectAssets)

	router.Route("/client/v1", func(r chi.Router) {
		r.Use(a.sameOriginGuard)
		r.With(a.limitByIP(a.rateLimits.VerifyPerMinute)).HandleFunc("/configs", a.configs)
		r.With(a.limitByIP(a.rateLimits.PasswordSetupPerMinute)).HandleFunc("/password/setup", a.setupPassword)
		r.With(a.limitByIP(a.rateLimits.UserLoginPerMinute)).HandleFunc("/login", a.login)
		r.With(a.limitByIP(a.rateLimits.UserLoginPerMinute)).HandleFunc("/auth/refresh", a.refresh)
		r.With(a.limitByIP(a.rateLimits.RecoveryPerMinute)).HandleFunc("/recover", a.recover)
		r.HandleFunc("/logout", a.logout)
		r.HandleFunc("/session/configs", a.sessionConfigs)
		r.With(a.limitByIP(a.rateLimits.QRPerMinute)).Get("/session/configs/{id}/download", a.downloadConfig)
		r.With(a.limitByIP(a.rateLimits.QRPerMinute)).Get("/configs/{id}/download", a.downloadConfig)
		r.HandleFunc("/session/preferences", a.userPreferences)
		r.With(a.limitByIP(a.rateLimits.MutationsPerMinute)).HandleFunc("/session/connections", a.sessionConnections)
		r.With(a.limitByIP(a.rateLimits.RecoveryPerMinute)).HandleFunc("/session/recovery-code", a.sessionRecoveryCode)
		r.With(a.limitByIP(a.rateLimits.HPLinkPerMinute)).HandleFunc("/session/hp-link", a.sessionHPLink)
		r.With(a.limitByIP(a.rateLimits.QRPerMinute)).HandleFunc("/session/qr", a.sessionQR)
		r.HandleFunc("/events", a.eventsStream)
		r.With(a.limitByIP(a.rateLimits.HPLinkPerMinute)).HandleFunc("/hp-link", a.hpLink)
		r.With(a.limitByIP(a.rateLimits.QRPerMinute)).HandleFunc("/qr", a.qr)
	})
	router.With(a.limitByIP(a.rateLimits.ConnectPerMinute)).HandleFunc("/client/*", a.connectPage)

}
