package server

import (
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
	publicapp "laz/internal/server/common/web"
	subscriptionweb "laz/internal/server/subscriptions/web"
)

func (s *Server) Routes() http.Handler {
	newRouter := func() *chi.Mux {
		r := chi.NewRouter()
		r.Use(publicapp.ProblemMiddleware(s.problems), publicapp.NoIndexMiddleware, publicapp.SecurityHeaders)
		r.NotFound(publicapp.NotFound)
		return r
	}
	main, admin, client := newRouter(), newRouter(), newRouter()
	publicConfig := publicapp.Config{BlankPageHTML: s.blankPageHTML}
	if s.applicationSettings != nil {
		publicConfig.GetBlankPage = func() (string, error) { v, err := s.applicationSettings.Get(); return v.BlankPageHTML, err }
	}
	publicapp.New(publicConfig).Mount(main)
	admin.Post(cleanupReceiptPath, s.receiveCleanupReceipt)
	s.AdminApp().Mount(admin)
	s.ClientApp().Mount(client)
	subscriptionweb.New(subscriptionweb.Config{AbsoluteURL: publicapp.ClientURL(s.publicBaseURL), Store: s.store, RateLimits: s.rateLimits}).Mount(client)
	base, _ := url.Parse(s.publicBaseURL)
	host := "localhost"
	if base != nil && base.Hostname() != "" {
		host = strings.ToLower(base.Hostname())
	}
	admin.NotFound(func(w http.ResponseWriter, r *http.Request) {
		publicapp.RedirectToCover(s.publicBaseURL, w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.Host
		if h, _, err := net.SplitHostPort(name); err == nil {
			name = h
		}
		switch strings.ToLower(name) {
		case "admin." + host:
			admin.ServeHTTP(w, r)
		case "client." + host:
			client.ServeHTTP(w, r)
		case host:
			main.ServeHTTP(w, r)
		default:
			if r.URL.Path == "/healthz" && (name == "127.0.0.1" || name == "::1" || name == "localhost") {
				main.ServeHTTP(w, r)
				return
			}
			publicapp.NotFound(w, r)
		}
	})
}
