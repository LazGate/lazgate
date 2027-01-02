package shoes

import (
	"context"
	"encoding/json"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"

	"golang.org/x/crypto/bcrypt"
	pb "laz/generated/nodeproto/shoes"
	"laz/internal/agent/shoes/config"
	store "laz/internal/agent/store"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
)

// TestOfflineAdapter runs the production agent with a pre-synced test DB.
// The peer panel is deliberately absent. Only use private temporary paths.
func TestOfflineAdapter(t *testing.T) {
	if os.Getenv("SHOES_OFFLINE_INTEROP") != "1" {
		t.Skip("requires Shoes scripts/hy2/managed_interop.py")
	}
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if root == "/" || filepath.Dir(root) != "/tmp" {
		t.Fatal("temporary working directory required")
	}
	cfgFile := filepath.Join(root, "agent.yaml")
	cfg, err := config.LoadFile(cfgFile)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.StatePath != filepath.Join(root, "state.db") || cfg.TransportPath != filepath.Join(root, "transport.db") || cfg.AgentGRPCTarget != "127.0.0.1:1" {
		t.Fatal("expected isolated fixture")
	}
	if _, err = os.Stat(cfg.StatePath); os.IsNotExist(err) {
		var users map[util.UUID]string
		if json.Unmarshal([]byte(os.Getenv("HY2_TEST_USERS")), &users) != nil || len(users) != 2 {
			t.Fatal("expected test users")
		}
		db, err := store.Open(cfg.StatePath)
		if err != nil {
			t.Fatal(err)
		}
		for id, secret := range users {
			hash, err := bcrypt.GenerateFromPassword([]byte(secret), bcrypt.DefaultCost)
			if err != nil {
				t.Fatal(err)
			}
			u, err := (credentialRuntime{}).ApplyCredential(t.Context(), &pb.CredentialChange{ConnectionId: protocol.ToProtoUUID(id), Payload: &pb.Credential{PasswordHash: string(hash)}})
			if err != nil {
				t.Fatal(err)
			}
			if err = db.UpsertAuthUser(t.Context(), u); err != nil {
				t.Fatal(err)
			}
		}
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer cancel()
	if err = Run(ctx, cfg, "test"); err != nil {
		t.Fatal(err)
	}
}
