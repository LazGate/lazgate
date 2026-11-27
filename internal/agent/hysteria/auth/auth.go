package auth

import (
	"context"
	"encoding/json"
	"laz/internal/agent/common/localauth"
	"net/http"
	"strings"

	agentstore "laz/internal/agent/store"
)

type Store interface {
	GetAuthUserByNativeAuthID(context.Context, string) (agentstore.AuthUser, error)
}

type Server struct {
	store Store
}

type Request struct {
	Addr string `json:"addr"`
	Auth string `json:"auth"`
	TX   int64  `json:"tx"`
}

type Response struct {
	OK  bool   `json:"ok"`
	ID  string `json:"id,omitempty"`
	Msg string `json:"msg,omitempty"`
}

func New(st Store) *Server {
	return &Server{store: st}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/auth", s.auth)
	return mux
}

func (s *Server) auth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req Request
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		write(w, Response{OK: false, Msg: "not allowed"})
		return
	}
	nativeAuthID, password := splitAuth(req.Auth)
	if nativeAuthID == "" || password == "" {
		write(w, Response{OK: false, Msg: "not allowed"})
		return
	}
	user, err := localauth.Verify(r.Context(), s.store, nativeAuthID, password)
	if err != nil {
		write(w, Response{OK: false, Msg: "not allowed"})
		return
	}
	write(w, Response{OK: true, ID: user.NativeAuthID})
}

func splitAuth(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	before, after, ok := strings.Cut(raw, ":")
	if !ok {
		return "", raw
	}
	return before, after
}

func write(w http.ResponseWriter, res Response) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(res)
}
