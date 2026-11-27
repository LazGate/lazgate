package web

import (
	"net/http"
)

// AbsoluteURL binds the configured public base to the request URL builder.
func AbsoluteURL(baseURL string) func(*http.Request, string) string {
	return func(r *http.Request, path string) string {
		if baseURL != "" {
			return baseURL + path
		}
		scheme := "http"
		if RequestIsHTTPS(r) {
			scheme = "https"
		}
		return scheme + "://" + r.Host + path
	}
}
