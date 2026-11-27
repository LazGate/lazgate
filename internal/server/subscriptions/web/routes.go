package web

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/httprate"

	"laz/internal/server/common/web/ratelimit"
	subscriptionssvc "laz/internal/server/subscriptions"
)

type App struct {
	access        *subscriptionssvc.Access
	store         Store
	subscriptions *subscriptionssvc.Service
	rateLimits    ratelimit.Config
}
type Config struct {
	Store         Store
	Subscriptions *subscriptionssvc.Service
	RateLimits    ratelimit.Config
}

func New(c Config) *App {
	return &App{access: subscriptionssvc.NewAccess(c.Store), store: c.Store, subscriptions: c.Subscriptions, rateLimits: c.RateLimits.Normalize()}
}
func (a *App) Mount(router chi.Router) {
	router.With(a.limitByIP(a.rateLimits.SubscriptionsPerMinute)).HandleFunc("/c/*", a.shortSubscription)
	router.With(a.limitByIP(a.rateLimits.SubscriptionsPerMinute)).HandleFunc("/hp/*", a.hpSubscription)
	router.With(a.limitByIP(a.rateLimits.SubscriptionsPerMinute)).HandleFunc("/sub/*", a.subscription)
}
func (a *App) limitByIP(limit int) func(http.Handler) http.Handler {
	if !a.rateLimits.Enabled {
		return func(next http.Handler) http.Handler { return next }
	}
	return httprate.LimitByIP(limit, time.Minute)
}
