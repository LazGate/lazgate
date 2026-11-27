package web

import (
	"encoding/json"
	"net/http"
	"strings"

	adminsvc "laz/internal/server/admin"
	"laz/internal/server/common/model"
)

// LocalControlHandler must only be mounted on a private Unix socket, never TCP.
func LocalControlHandler(st LocalControlStore) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodPost || r.URL.Path != "/reset-password" || r.Header.Get("X-LazGate-Local") != "1" {
			http.Error(w, "invalid local command", http.StatusBadRequest)
			return
		}
		var input struct {
			Login string `json:"login"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			http.Error(w, "invalid reset request", http.StatusBadRequest)
			return
		}
		identity, err := st.FindActiveAdminIdentityByLogin(strings.TrimSpace(input.Login))
		if err != nil {
			http.Error(w, "active administrator not found", http.StatusNotFound)
			return
		}
		password, err := adminsvc.ResetAdminPassword(st, identity)
		if err != nil {
			http.Error(w, "password reset failed; no changes were committed", http.StatusInternalServerError)
			return
		}
		if _, err := st.CreateAuditLog(model.AuditLog{Actor: "local-console", Action: "admin.password_reset", EntityType: "admin_identity", EntityID: identity.ID, Details: `{"source":"local-console","sessions":"all_revoked"}`}); err != nil {
			http.Error(w, "password was reset and sessions revoked, but audit recording failed", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"temporary_password": password})
	})
}

type LocalControlStore interface {
	adminsvc.PasswordResetStore
	FindActiveAdminIdentityByLogin(string) (model.AuthIdentity, error)
	CreateAuditLog(model.AuditLog) (model.AuditLog, error)
}
