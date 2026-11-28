package web

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/httprate"
	httpx "laz/internal/server/common/web"

	"laz/internal/server/common/web/ratelimit"
	subscriptionssvc "laz/internal/server/subscriptions"
)

type App struct {
	absoluteURL func(*http.Request, string) string
	access      *subscriptionssvc.Access
	store       Store
	rateLimits  ratelimit.Config
}
type Config struct {
	AbsoluteURL func(*http.Request, string) string
	Store       Store
	RateLimits  ratelimit.Config
}

func New(c Config) *App {
	if c.AbsoluteURL == nil {
		c.AbsoluteURL = httpx.AbsoluteURL("")
	}
	return &App{absoluteURL: c.AbsoluteURL, access: subscriptionssvc.NewAccess(c.Store), store: c.Store, rateLimits: c.RateLimits.Normalize()}
}
func (a *App) Mount(router chi.Router) {
	router.With(a.limitByIP(a.rateLimits.SubscriptionsPerMinute)).Get("/export-group/*", a.groupRepresentation)
	router.With(a.limitByIP(a.rateLimits.SubscriptionsPerMinute)).Get("/export/*", a.representation)
}
func (a *App) limitByIP(limit int) func(http.Handler) http.Handler {
	if !a.rateLimits.Enabled {
		return func(next http.Handler) http.Handler { return next }
	}
	return httprate.LimitByIP(limit, time.Minute)
}
