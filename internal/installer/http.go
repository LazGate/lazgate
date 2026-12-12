package installer

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"laz/internal/common/diagnostics"
	"laz/internal/common/security/token"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func equal(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
func (e *Engine) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		host, port, err := net.SplitHostPort(r.Host)
		if err != nil || host != "127.0.0.1" || port == "" {
			http.Error(w, "invalid Host", 403)
			return
		}
		origin := r.Header.Get("Origin")
		if origin != "" && origin != "http://"+r.Host {
			http.Error(w, "invalid Origin", 403)
			return
		}
		if r.URL.Path == "/api/launcher/grpc" {
			e.launcherGRPC(w, r)
			return
		}
		if r.URL.Path == "/api/launcher" {
			e.launcherHeartbeat(w, r)
			return
		}
		if r.URL.Path == "/api/identity" {
			e.mu.Lock()
			defer e.mu.Unlock()
			if r.Method != "GET" || time.Now().After(e.access.Expires) || !equal(r.Header.Get("Authorization"), "Bearer "+e.access.Secret.String()) {
				http.Error(w, "unauthorized", 401)
				return
			}
			reply(w, map[string]any{"id": e.state.ID})
			return
		}
		if r.URL.Path == "/api/session" {
			if r.Method != "POST" || origin != "http://"+r.Host {
				http.Error(w, "same-origin POST required", 403)
				return
			}
			var input struct {
				Secret string `json:"secret"`
			}
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&input) != nil {
				http.Error(w, "bad request", 400)
				return
			}
			e.mu.Lock()
			defer e.mu.Unlock()
			if time.Now().After(e.access.Expires) || !equal(input.Secret, e.access.Secret.String()) {
				http.Error(w, "Доступ истёк. Запустите локальный скрипт повторно", 401)
				return
			}
			s, err := token.New()
			if err != nil {
				http.Error(w, "entropy unavailable", 500)
				return
			}
			for k, v := range e.sessions {
				if time.Now().After(v) {
					delete(e.sessions, k)
				}
			}
			if len(e.sessions) > 32 {
				http.Error(w, "too many sessions", 429)
				return
			}
			e.sessions[s] = time.Now().Add(SessionTTL)
			e.last = time.Now()
			reply(w, map[string]string{"session": s.String()})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			e.mu.Lock()
			defer e.mu.Unlock()
			s, err := token.Parse(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
			expires, ok := e.sessions[s]
			if err != nil || !ok || time.Now().After(expires) {
				http.Error(w, "Доступ истёк. Перезапустите локальный скрипт", 401)
				return
			}
			if r.Method != "GET" && origin != "http://"+r.Host {
				http.Error(w, "same-origin POST required", 403)
				return
			}
			e.last = time.Now()
			if err := e.refresh(); err != nil {
				http.Error(w, "cannot read state", 500)
				return
			}
			if !e.active && e.state.Status == "running" {
				if f, err := lock(e.dir); err == nil {
					_, _ = e.script("recover", f, "")
					f.Close()
					_ = e.refresh()
				}
			}
			switch r.URL.Path {
			case "/api/state":
				if r.Method != "GET" {
					http.Error(w, "method", 405)
					return
				}
				ufw, err := e.ufwReceipt()
				if err != nil {
					http.Error(w, "cannot read UFW receipt", 500)
					return
				}
				probe := e.grpcReceipt()
				reply(w, struct {
					State
					UFW            *ufwReceipt        `json:"ufw,omitempty"`
					InitialUFW     string             `json:"initial_ufw,omitempty"`
					ServerTime     int64              `json:"server_time"`
					LauncherOnline bool               `json:"launcher_online"`
					GRPCTargets    []grpcAddressCheck `json:"grpc_targets,omitempty"`
					GRPCDNS        []int              `json:"grpc_dns"`
					GRPCVerified   []int              `json:"grpc_verified,omitempty"`
					GRPCSaveError  string             `json:"grpc_save_error,omitempty"`
					GRPCDNSFailed  bool               `json:"grpc_dns_failed,omitempty"`
					GRPCFamily     string             `json:"external_grpc_family,omitempty"`
					GRPC           string             `json:"external_grpc,omitempty"`
				}{e.state, ufw, e.initialUFW, time.Now().Unix(), time.Since(e.launcherSeen) < launcherInterval, probe.Targets, probe.Published, probe.Completed, probe.SaveError, probe.DNSFailed, e.grpcFamily(probe), e.grpcStatus()})
			case "/api/check", "/api/start":
				if r.Method != "POST" {
					http.Error(w, "method", 405)
					return
				}
				if e.state.Status == "running" || e.state.Status == "done" {
					http.Error(w, "operation already confirmed", 409)
					return
				}
				c, err := decodeConfig(http.MaxBytesReader(w, r.Body, 512*1024))
				if err != nil {
					http.Error(w, "bad config", 400)
					return
				}
				if e.state.Status != "draft" {
					c = e.state.Config
				}
				if fields := c.Validate(); len(fields) > 0 {
					w.WriteHeader(422)
					reply(w, map[string]any{"fields": fields})
					return
				}
				if r.URL.Path == "/api/check" {
					reply(w, e.check(c))
					return
				}
				f, err := lock(e.dir)
				if err != nil {
					http.Error(w, diagnostics.Text(err.Error()), 409)
					return
				}
				path, err := e.configFile(c)
				if err != nil {
					f.Close()
					http.Error(w, "cannot save config", 500)
					return
				}
				_, err = e.script("confirm", f, path, r.Header.Get("X-Lazgate-UFW-Review"))
				os.Remove(path)
				if err != nil {
					f.Close()
					http.Error(w, diagnostics.Text(err.Error()), 409)
					return
				}
				_ = e.refresh()
				e.active = true
				go e.execute(f)
				reply(w, e.state)
			case "/api/grpc/retry":
				if r.Method != http.MethodPost {
					http.Error(w, "method", http.StatusMethodNotAllowed)
					return
				}
				if e.grpcStatus() != "failed" {
					http.Error(w, "no failed gRPC check for this installation", http.StatusConflict)
					return
				}
				if err := os.Remove(filepath.Join(e.dir, "grpc-check.json")); err != nil && !os.IsNotExist(err) {
					http.Error(w, "cannot reset gRPC check", http.StatusInternalServerError)
					return
				}
				e.grpcUnsaved = nil
				e.finished = time.Now()
				w.WriteHeader(http.StatusNoContent)
			case "/api/finish":
				if r.Method != "POST" {
					http.Error(w, "method", 405)
					return
				}
				receipt, err := e.ufwReceipt()
				if err != nil || receipt != nil && (receipt.Phase == "waiting" || receipt.Phase == "preparing" || receipt.Phase == "restoring" || receipt.Phase == "restore_failed") || e.state.Status == "running" || e.grpcBlocksFinish() {
					http.Error(w, "installation in progress", 409)
					return
				}
				reply(w, map[string]bool{"closed": true})
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					_ = e.server.Shutdown(ctx)
				}()
			default:
				http.NotFound(w, r)
			}
			return
		}
		if r.Method != "GET" {
			http.Error(w, "method", 405)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "" {
			path = "index.html"
		}
		if path != "index.html" && path != "app.js" && path != "i18n.js" && path != "style.css" {
			http.NotFound(w, r)
			return
		}
		b, err := assets.ReadFile("web/" + path)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(path, ".js") {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		}
		if strings.HasSuffix(path, ".css") {
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
		}
		w.Write(b)
	})
}

type Check struct {
	Plan    *ufwPlan `json:"plan,omitempty"`
	Name    string   `json:"name"`
	Level   string   `json:"level"`
	Message string   `json:"message"`
}

type CheckedConfig struct {
	CheckAttempts []StepAttempt     `json:"check_attempts,omitempty"`
	UFWReview     string            `json:"ufw_review,omitempty"`
	Config        Config            `json:"config"`
	Fields        map[string]string `json:"fields"`
	Checks        []Check           `json:"checks"`
}

func (e *Engine) check(c Config) CheckedConfig {
	result := CheckedConfig{Config: c, Fields: map[string]string{}, Checks: []Check{}}
	f, err := lock(e.dir)
	if err == nil {
		defer f.Close()
		var path string
		path, err = e.configFile(c)
		if err == nil {
			defer os.Remove(path)
			var b []byte
			b, err = e.script("check", f, path)
			if err == nil {
				err = json.Unmarshal(b, &result)
			}
		}
	}
	if err != nil {
		result.Checks = append(result.Checks, Check{Name: "Права, каталоги, сервисы и порты", Level: "error", Message: diagnostics.Text(err.Error())})
	}
	return result
}

// renewHandler is served only on a Unix socket inside the root-only state directory.
func (e *Engine) renewHandler(w http.ResponseWriter, r *http.Request) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if r.Method != "POST" || r.URL.Path != "/control/renew" || !equal(r.Header.Get("Authorization"), "Bearer "+e.access.Secret.String()) {
		http.Error(w, "unauthorized", 401)
		return
	}
	e.access.Expires = time.Now().Add(AccessTTL)
	if err := atomicJSON(e.dir+"/access.json", e.access); err != nil {
		http.Error(w, "cannot persist access", 500)
		return
	}
	e.last = time.Now()
	e.launcherSeen = e.last
	reply(w, e.access)
}

// Missing keys get shared defaults; explicit nulls and unknown fields are invalid.
func decodeConfig(reader io.Reader) (Config, error) {
	c := DefaultConfig()
	var raw map[string]json.RawMessage
	decoder := json.NewDecoder(reader)
	if err := decoder.Decode(&raw); err != nil {
		return c, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return c, io.ErrUnexpectedEOF
	}
	if raw == nil {
		return c, io.ErrUnexpectedEOF
	}
	for _, value := range raw {
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return c, io.ErrUnexpectedEOF
		}
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return c, err
	}
	decoder = json.NewDecoder(bytes.NewReader(b))
	decoder.DisallowUnknownFields()
	err = decoder.Decode(&c)
	return c, err
}
