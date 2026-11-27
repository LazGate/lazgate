package auth

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"

	"laz/internal/agent/common/localauth"
	masqueprotocol "laz/internal/common/protocol/masque"
	"laz/internal/common/util"
)

// MASQUE requires a strict {ok,id} response; Hysteria's msg field is not accepted.
type response struct {
	OK bool   `json:"ok"`
	ID string `json:"id,omitempty"`
}

func Handler(st localauth.Store) http.Handler {
	mux := http.NewServeMux()
	slots := make(chan struct{}, 8)
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		write := func(res response) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			_ = json.NewEncoder(w).Encode(res)
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			write(response{})
			return
		}
		var req struct {
			Type      string `json:"type"`
			Username  string `json:"username"`
			Password  string `json:"password"`
			PublicKey string `json:"public_key"`
		}
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		d.DisallowUnknownFields()
		if d.Decode(&req) != nil || d.Decode(new(any)) != io.EOF {
			write(response{})
			return
		}
		if req.Type == "client_cert" {
			key, err := base64.StdEncoding.Strict().DecodeString(req.PublicKey)
			if err != nil || req.Username != "" || req.Password != "" || base64.StdEncoding.EncodeToString(key) != req.PublicKey {
				write(response{})
				return
			}
			nativeID, err := masqueprotocol.PublicKeyID(key)
			if err != nil {
				write(response{})
				return
			}
			user, err := st.GetAuthUserByNativeAuthID(r.Context(), nativeID)
			if err != nil || user.ConnectionID.IsZero() {
				write(response{})
				return
			}
			write(response{OK: true, ID: user.ConnectionID.String()})
			return
		}
		if req.Type != "basic" || req.PublicKey != "" {
			write(response{})
			return
		}
		id, err := util.Parse(req.Username)
		if err != nil || id.IsZero() || req.Username != id.String() {
			write(response{})
			return
		}
		user, err := localauth.Verify(r.Context(), st, req.Username, req.Password)
		if err != nil || user.ConnectionID != id {
			write(response{})
			return
		}
		write(response{OK: true, ID: id.String()})
	})
	return mux
}
