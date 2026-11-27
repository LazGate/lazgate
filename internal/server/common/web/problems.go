package web

import (
	"context"
	"errors"
	"fmt"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"laz/internal/common/diagnostics"
	"laz/internal/server/common/problems"
	"net/http"
	"time"
)

type problemResponse struct {
	middleware.WrapResponseWriter
	detail         string
	requestContext context.Context
}

func (w *problemResponse) requestCanceled(err error) bool {
	return errors.Is(w.requestContext.Err(), context.Canceled) && errors.Is(err, context.Canceled)
}

func (w *problemResponse) Flush() { _ = w.FlushError() }
func (w *problemResponse) FlushError() error {
	return http.NewResponseController(w.WrapResponseWriter).Flush()
}

func (w *problemResponse) diagnosticFailure(status int, err error) {
	if status >= 500 && err != nil {
		w.detail = diagnostics.Text(err.Error())
	}
}

// Record only server failures, never request bodies, query strings or credentials.
func ProblemMiddleware(journal problems.Store) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writer := &problemResponse{WrapResponseWriter: middleware.NewWrapResponseWriter(w, r.ProtoMajor), requestContext: r.Context()}
			panicked := false
			defer func() {
				if value := recover(); value != nil {
					panicked = true
					writer.detail = diagnostics.Text(fmt.Sprint(value))
					LogError(500, fmt.Errorf("request panic: %s", writer.detail))
					if writer.Status() == 0 {
						Error(writer, 500, "internal error")
					}
				}
				if journal == nil || (!panicked && writer.Status() < 500) {
					return
				}
				pattern := "unmatched"
				if route := chi.RouteContext(r.Context()); route != nil && route.RoutePattern() != "" {
					pattern = route.RoutePattern()
				}
				method := r.Method
				switch method {
				case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
				default:
					method = "OTHER"
				}
				ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Second)
				defer cancel()
				problems.SaveError(journal.ReportProblem(ctx, problems.Observation{Key: "http:" + method + ":" + pattern, Kind: problems.Request, Subject: method + " " + pattern, Detail: writer.detail}))
			}()
			next.ServeHTTP(writer, r)
		})
	}
}
