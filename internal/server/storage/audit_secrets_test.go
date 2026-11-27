package store

import (
	"strings"
	"testing"

	"laz/internal/server/common/model"
)

func TestAuditSecretsRemovedBeforePersistence(t *testing.T) {
	st := openTargetSQLite(t)
	saved, err := st.CreateAuditLog(model.AuditLog{Actor: "test", Action: "test", Details: `{"role":"admin","credentials":{"password":"canary"},"error":"postgres://user:canary@db/app"}`})
	if err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := st.db.QueryRow("select details from audit_logs where id=?", saved.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "canary") || strings.Contains(saved.Details, "canary") || !strings.Contains(raw, "admin") {
		t.Fatal("secret persisted or useful audit metadata removed")
	}
}
