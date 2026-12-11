package web

import (
	"net/http"

	httpx "laz/internal/server/common/web"

	"github.com/go-chi/chi/v5"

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
	router.With(a.rateLimits.LimitByIP(a.rateLimits.SubscriptionsPerMinute)).Get("/export-group/*", a.groupRepresentation)
	router.With(a.rateLimits.LimitByIP(a.rateLimits.SubscriptionsPerMinute)).Get("/export/*", a.representation)
}
