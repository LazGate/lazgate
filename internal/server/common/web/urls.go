package web

import (
	"net/http"
	"net/url"
	"strings"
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

// Subdomain preserves the configured scheme and optional port.
func Subdomain(base, label string) string {
	if base == "" {
		return ""
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return ""
	}
	u.Host = label + "." + u.Host
	return strings.TrimRight(u.String(), "/")
}

// MainOrigin derives only local development origins from the request.
// Production redirects never reflect a supplied Host, path or query.
func MainOrigin(base string, r *http.Request) string {
	if base != "" {
		return strings.TrimRight(base, "/")
	}
	u := url.URL{Scheme: "http", Host: "localhost"}
	if RequestIsHTTPS(r) {
		u.Scheme = "https"
	}
	if port := (&url.URL{Host: r.Host}).Port(); port != "" {
		u.Host += ":" + port
	}
	return u.String()
}

func RedirectToCover(base string, w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, MainOrigin(base, r)+"/", http.StatusFound)
}

func ClientURL(base string) func(*http.Request, string) string {
	return func(r *http.Request, path string) string {
		return Subdomain(MainOrigin(base, r), "client") + path
	}
}
