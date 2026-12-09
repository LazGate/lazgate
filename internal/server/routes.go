package server

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	publicapp "laz/internal/server/common/web"
	subscriptionweb "laz/internal/server/subscriptions/web"
)

func (s *Server) Routes() http.Handler {
	router := chi.NewRouter()
	router.Use(publicapp.ProblemMiddleware(s.problems))
	router.Use(publicapp.NoIndexMiddleware)
	router.Use(publicapp.SecurityHeaders)
	router.NotFound(publicapp.NotFound)
	publicConfig := publicapp.Config{BlankPageHTML: s.blankPageHTML}
	if s.applicationSettings != nil {
		publicConfig.GetBlankPage = func() (string, error) { v, err := s.applicationSettings.Get(); return v.BlankPageHTML, err }
	}
	publicapp.New(publicConfig).Mount(router)
	router.Post(cleanupReceiptPath, s.receiveCleanupReceipt)
	s.AdminApp().Mount(router)
	s.ClientApp().Mount(router)
	subscriptionweb.New(subscriptionweb.Config{AbsoluteURL: publicapp.AbsoluteURL(s.publicBaseURL), Store: s.store, RateLimits: s.rateLimits}).Mount(router)
	return router
}
