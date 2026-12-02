package web

import (
	"encoding/json"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/hysteria"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"net/http/httptest"
	"testing"
)

func TestCleanupFromUnregisteredInstallationCheckpoint(t *testing.T) {
	node, instance, installation := util.New(), util.New(), util.New()
	input := map[string]any{"ssh_host": "192.0.2.1", "ssh_port": 2222, "node_name": "incomplete"}
	for _, protocol := range []struct{ kind, prefix, key string }{
		{"hysteria2.install", "hysteria", "private_key"}, {"amneziawg.install", "awg", "private_key"}, {"masque.install", "masque", "ssh_key"},
	} {
		for _, phase := range []string{"bootstrap", "system", "protocol"} {
			t.Run(protocol.kind+"/"+phase, func(t *testing.T) {
				identity := map[string]any{"node_id": node, "node_instance_id": instance, "instance_id": instance, "installation_id": installation, protocol.key: "management-secret"}
				seed := map[string]any{"input": input}
				if protocol.prefix == "awg" {
					seed["identity"] = identity
				} else {
					for k, v := range identity {
						seed[k] = v
					}
				}
				raw, _ := json.Marshal(seed)
				payload := raw
				if protocol.prefix != "masque" {
					payload, _ = json.Marshal(map[string]any{"state": seed})
				}
				saved := queue.Message{Type: protocol.prefix + ".install.prepare", Payload: payload}
				if phase == "bootstrap" {
					saved.Type = protocol.prefix + ".install.bootstrap"
					saved.Payload, _ = json.Marshal(operations.BootstrapJob{OperationID: util.New(), Seed: raw, Access: provisioning.SSHConfig{Host: "192.0.2.1", Port: 2222, User: "root", Password: "bootstrap-secret"}})
				}
				if phase == "system" {
					saved = operations.PrepareInstallSystem(util.New(), provisioning.SSHConfig{}, true, nil, saved)
				}
				id, principal := util.New(), util.New()
				got, msg, err := installationCleanupMessage(id, principal, protocol.kind, saved)
				if err != nil {
					t.Fatal(err)
				}
				var cleanup hysteria.HysteriaUninstallPayload
				if err = json.Unmarshal(msg.Payload, &cleanup); err != nil {
					t.Fatal(err)
				}
				s := cleanup.State
				if got != node || s.NodeID != node || s.Instance.ID != instance || s.InstallationID != installation || cleanup.OperationID != id || s.EventPrincipal != principal {
					t.Fatal("saved identities changed")
				}
				if s.Instance.Host != "192.0.2.1" || s.Instance.SSHPort != 2222 {
					t.Fatal("SSH target changed")
				}
				if phase == "bootstrap" {
					if s.SSHPassword != "bootstrap-secret" || s.Instance.SSHUser != "root" || s.Instance.SSHKey != "" {
						t.Fatal("bootstrap credentials lost")
					}
				} else if s.Instance.SSHKey != "management-secret" || s.SSHPassword != "" {
					t.Fatal("management key lost")
				}
			})
		}
	}
}

func TestCleanupRejectsIncompleteIdentityAndProtocolMismatch(t *testing.T) {
	for _, m := range []queue.Message{{Type: "awg.install.prepare", Payload: []byte(`{"state":{}}`)}, {Type: "hysteria.install.prepare", Payload: []byte(`{"state":{}}`)}, {Type: operations.InstallSystem, Payload: []byte(`{"next":{}}`)}} {
		if _, _, err := installationCleanupMessage(util.New(), util.New(), "amneziawg.install", m); err == nil {
			t.Fatal("invalid checkpoint accepted")
		}
	}
}

func TestInstallationCleanupRequiresWritePermission(t *testing.T) {
	response := httptest.NewRecorder()
	(&App{}).cleanupInstallation(response, httptest.NewRequest("POST", "/nodes/operations/unused/cleanup-vps", nil))
	if response.Code != 403 {
		t.Fatalf("status %d", response.Code)
	}
}
