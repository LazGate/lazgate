// loadtest drives real agent processors against an isolated LazGate server.
// Only the native VPN counters, runtime status and credential application are simulated.
package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	commonproto "laz/generated/nodeproto/agentcommon"
	awgproto "laz/generated/nodeproto/amnezia"
	hyproto "laz/generated/nodeproto/hysteria"
	masqueproto "laz/generated/nodeproto/masque"
	agent "laz/internal/agent/common"
	agentstore "laz/internal/agent/store"
	"laz/internal/common/protocol"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	nativeawg "laz/internal/server/agent/amnezia/config"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"

	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc"
)

type connection struct {
	ID, Node, User util.UUID
	Native         string
}
type control struct {
	Active     int
	IntervalMS int
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
func main() {
	mode := flag.String("mode", "agent", "populate or agent")
	kind := flag.String("kind", "hysteria", "hysteria, amnezia or masque")
	root := flag.String("root", "/lab", "isolated fixture")
	profileAddr := flag.String("profile-addr", os.Getenv("LOAD_PROFILE_ADDR"), "optional profiling HTTP bind address (LOAD_PROFILE_ADDR); disabled when empty")
	perNode := flag.Int("connections-per-node", 100, "fixture connections per protocol (1-200)")
	flag.Parse()
	if *kind != "hysteria" && *kind != "amnezia" && *kind != "masque" {
		log.Fatal("invalid protocol")
	}
	if *mode == "offline-seed" || *mode == "offline-drain" {
		check(runOffline(*mode, *kind, *root, *profileAddr))
		return
	}
	if *mode == "cleanup-bench" || *mode == "cleanup-commit-bench" {
		cleanupBench(*root, *mode == "cleanup-commit-bench")
		return
	}
	if *mode == "queries-after" {
		db, err := sql.Open("sqlite", "file:"+filepath.Join(*root, "server", "laz.db")+"?mode=ro&immutable=1")
		check(err)
		defer db.Close()
		for _, limit := range []int{500, 1000, 2000} {
			q := "select node_instance_id,request_id,connection_id from usage_records where aggregated=true and received_at_ms<? order by received_at_ms,node_instance_id,request_id,connection_id limit ?"
			for _, cutoff := range []int64{1, time.Now().UnixMilli()} {
				start := time.Now()
				rows, e := db.Query(q, cutoff, limit)
				check(e)
				n := 0
				for rows.Next() {
					n++
				}
				check(rows.Err())
				rows.Close()
				raw, _ := json.Marshal(map[string]any{"limit": limit, "cutoff": cutoff, "rows": n, "seconds": time.Since(start).Seconds()})
				fmt.Println(string(raw))
			}
			rows, e := db.Query("explain query plan "+q, 1, limit)
			check(e)
			for rows.Next() {
				var id, parent, unused int
				var detail string
				check(rows.Scan(&id, &parent, &unused, &detail))
				fmt.Println(detail)
			}
			rows.Close()
		}
		return
	}
	if *mode == "admin" {
		db, err := store.OpenSQLiteWithAuth(filepath.Join(*root, "server", "laz.db"), filepath.Join(*root, "server", "auth.db"))
		check(err)
		defer db.Close()
		password := os.Getenv("LOAD_ADMIN_PASSWORD")
		if password == "" {
			log.Fatal("LOAD_ADMIN_PASSWORD required")
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		check(err)
		login := os.Getenv("LOAD_ADMIN_LOGIN")
		if login == "" {
			login = "load-admin"
		}
		identity, err := db.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindAdmin, Login: login, DisplayName: "Load Admin", Status: model.StatusActive, VerifiedAt: time.Now()})
		check(err)
		_, err = db.CreateAuthCredential(model.AuthCredential{IdentityID: identity.ID, Type: model.AuthCredentialTypePassword, SecretHash: string(hash), Status: model.StatusActive})
		check(err)
		_, err = db.CreateAdminProfile(model.AdminProfile{IdentityID: identity.ID, Role: model.AdminRoleOwner, Status: model.StatusActive})
		check(err)
		return
	}
	if *mode == "populate" {
		if *perNode < 1 || *perNode > 200 {
			log.Fatal("connections-per-node must be 1-200")
		}
		populate(*root, *perNode)
		return
	}
	cfg := agent.Config{}
	check(agent.LoadYAMLFile(filepath.Join(*root, *kind, "agent.yaml"), &cfg))
	cfg.MTLS = agent.MTLS{CAFile: filepath.Join(*root, *kind, "server.crt"), CertFile: filepath.Join(*root, *kind, "node.crt"), KeyFile: filepath.Join(*root, *kind, "node.key")}
	cfg.StatePath = "/state/state.db"
	cfg.TransportPath = "/state/transport.db"
	st, err := agentstore.Open(cfg.StatePath)
	check(err)
	defer st.Close()
	tr, err := queue.OpenSQLite(cfg.TransportPath)
	check(err)
	defer tr.Close()
	raw, err := os.ReadFile(filepath.Join(*root, "connections.json"))
	check(err)
	var all []connection
	check(json.Unmarshal(raw, &all))
	source := &source{root: *root, rx: map[util.UUID]int64{}, tx: map[util.UUID]int64{}, started: time.Now()}
	for _, c := range all {
		if c.Node == cfg.NodeID {
			source.connections = append(source.connections, c)
			check(st.UpsertAuthUser(context.Background(), agentstore.AuthUser{ConnectionID: c.ID, NativeAuthID: c.Native, NativeMeta: json.RawMessage("{}")}))
		}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	pc := agent.ProcessorConfig{Identity: cfg.Identity(), AgentVersion: "loadtest", ProtocolVersion: "agent-grpc-v1", ReadInvocation: func(context.Context, string) (string, error) { return "11111111111141118111111111111111", nil }, TelemetryInterval: 30 * time.Second, HeartbeatInterval: 20 * time.Second, CredentialSyncInterval: 30 * time.Second, ReconnectMinBackoff: time.Second, ReconnectMaxBackoff: 5 * time.Minute}
	pc.AgentSettings = cfg.AgentSettings.Value
	if v := os.Getenv("LOAD_INTERVAL"); v != "" {
		pc.TelemetryInterval, err = time.ParseDuration(v)
		check(err)
	}
	stopProfile, err := startAgentProfile(*profileAddr, *kind, pc.TelemetryInterval, cfg.StatePath, cfg.TransportPath)
	check(err)
	defer stopProfile()
	if *kind == "hysteria" {
		client := agent.NewProtocolClient[*hyproto.EditServerConfig, *hyproto.AuthManifestResponse, *hyproto.ServerMessage](cfg.Identity(), cfg, "loadtest", "agent-grpc-v1", tr)
		syncer := agent.CredentialSync[*hyproto.CredentialChange]{Store: st,
			Source:  agent.ManifestSource[*hyproto.CredentialChange, *hyproto.AuthManifestResponse]{Fetch: client.AuthManifest},
			Runtime: syntheticCredentials[*hyproto.CredentialChange]{native: func(c *hyproto.CredentialChange) string { return c.GetPayload().GetNativeAuthId() }}}
		d := &delegate[*hyproto.EditServerConfig, *hyproto.ServerMessage]{source: source, collector: agent.NewTelemetryCollector(source, st), open: func(ctx context.Context, c grpc.ClientConnInterface) (agent.Stream[*hyproto.ServerMessage], error) {
			return hyproto.NewAgentClient(c).Connect(ctx)
		}, sync: func(ctx context.Context, since int64) (int64, error) {
			return syncer.Sync(ctx, since == 0)
		}}
		check(agent.NewProcessor(pc, client, d, st, tr).Run(ctx))
	} else if *kind == "masque" {
		pc.ProtocolVersion = "masque-agent-grpc-v1"
		client := agent.NewProtocolClient[*masqueproto.EditServerConfig, *masqueproto.AuthManifestResponse, *masqueproto.ServerMessage](cfg.Identity(), cfg, "loadtest", pc.ProtocolVersion, tr)
		syncer := agent.CredentialSync[*masqueproto.CredentialChange]{Store: st,
			Source: agent.ManifestSource[*masqueproto.CredentialChange, *masqueproto.AuthManifestResponse]{Fetch: client.AuthManifest},
			Runtime: syntheticCredentials[*masqueproto.CredentialChange]{native: func(c *masqueproto.CredentialChange) string {
				id, _ := protocol.FromProtoUUID(c.GetConnectionId())
				return id.String()
			}}}
		d := &delegate[*masqueproto.EditServerConfig, *masqueproto.ServerMessage]{source: source, collector: agent.NewTelemetryCollector(source, st), open: func(ctx context.Context, c grpc.ClientConnInterface) (agent.Stream[*masqueproto.ServerMessage], error) {
			return masqueproto.NewAgentClient(c).Connect(ctx)
		}, sync: func(ctx context.Context, since int64) (int64, error) { return syncer.Sync(ctx, since == 0) }}
		check(agent.NewProcessor(pc, client, d, st, tr).Run(ctx))
	} else {
		client := agent.NewProtocolClient[*awgproto.EditServerConfig, *awgproto.AuthManifestResponse, *awgproto.ServerMessage](cfg.Identity(), cfg, "loadtest", "amnezia-agent-grpc-v1", tr)
		syncer := agent.CredentialSync[*awgproto.CredentialChange]{Store: st,
			Source:  agent.ManifestSource[*awgproto.CredentialChange, *awgproto.AuthManifestResponse]{Fetch: client.AuthManifest},
			Runtime: syntheticCredentials[*awgproto.CredentialChange]{native: func(c *awgproto.CredentialChange) string { return c.GetPayload().GetPublicKey() }}}
		pc.ProtocolVersion = "amnezia-agent-grpc-v1"
		d := &delegate[*awgproto.EditServerConfig, *awgproto.ServerMessage]{source: source, collector: agent.NewTelemetryCollector(source, st), open: func(ctx context.Context, c grpc.ClientConnInterface) (agent.Stream[*awgproto.ServerMessage], error) {
			return awgproto.NewAgentClient(c).Connect(ctx)
		}, sync: func(ctx context.Context, since int64) (int64, error) {
			return syncer.Sync(ctx, since == 0)
		}}
		check(agent.NewProcessor(pc, client, d, st, tr).Run(ctx))
	}
}

// Exercise shared synchronization and persistence, simulating only native VPN calls.
type syntheticCredentials[T agent.ManifestChange] struct{ native func(T) string }

func (s syntheticCredentials[T]) ApplyCredential(_ context.Context, c T) (agentstore.AuthUser, error) {
	id, err := protocol.FromProtoUUID(c.GetConnectionId())
	if err != nil {
		return agentstore.AuthUser{}, err
	}
	return agentstore.AuthUser{ConnectionID: id, NativeAuthID: s.native(c), NativeMeta: json.RawMessage(`{}`)}, nil
}
func (syntheticCredentials[T]) RemoveCredential(context.Context, agentstore.AuthUser) error {
	return nil
}

type source struct {
	root        string
	connections []connection
	rx, tx      map[util.UUID]int64
	started     time.Time
	mu          sync.Mutex
}

func (s *source) ReadTelemetry(ctx context.Context, at time.Time) agent.NativeTelemetry {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := control{Active: 300}
	if raw, err := os.ReadFile(filepath.Join(s.root, "control.json")); err == nil {
		_ = json.Unmarshal(raw, &c)
	}
	n := min(len(s.connections), max(0, c.Active/3))
	out := agent.NativeTelemetry{}
	if len(s.connections) == 0 {
		return out
	}
	// Rotation represents reconnects of existing named connections, not new database entities.
	offset := int(time.Since(s.started)/(20*time.Minute)) % len(s.connections)
	for i := 0; i < n; i++ {
		v := s.connections[(offset+i)%len(s.connections)]
		s.rx[v.ID] += 65536
		s.tx[v.ID] += 1048576
		out.Traffic = append(out.Traffic, agent.NativeTrafficRecord{NativeAuthID: v.Native, RXBytes: s.rx[v.ID], TXBytes: s.tx[v.ID]})
		out.Online = append(out.Online, agent.NativeOnlineRecord{NativeAuthID: v.Native, Count: 1})
	}
	return out
}

type delegate[C agent.ServerConfigCommand, S agent.ServerMessage[C]] struct {
	source    *source
	collector *agent.TelemetryCollector
	open      func(context.Context, grpc.ClientConnInterface) (agent.Stream[S], error)
	sync      func(context.Context, int64) (int64, error)
	cursor    int64
}

func (d *delegate[C, S]) OpenStream(ctx context.Context, c grpc.ClientConnInterface) (agent.Stream[S], error) {
	return d.open(ctx, c)
}
func (d *delegate[C, S]) SyncCredentials(ctx context.Context, _ agent.SyncRequest) (int64, error) {
	v, e := d.sync(ctx, d.cursor)
	if e == nil {
		d.cursor = v
	}
	return v, e
}
func (d *delegate[C, S]) CollectTelemetry(ctx context.Context) agent.TelemetrySnapshot {
	return d.collector.Collect(ctx)
}
func (d *delegate[C, S]) RuntimeStatus(context.Context) (string, error) { return "active", nil }
func (d *delegate[C, S]) ApplyServerConfig(context.Context, C) *commonproto.ServerConfigApplyResult {
	return &commonproto.ServerConfigApplyResult{Status: "failed", Error: "load test does not apply VPN settings"}
}
func (d *delegate[C, S]) ExecuteRuntimeCommand(context.Context, *commonproto.RuntimeCommand) *commonproto.RuntimeCommandResult {
	return &commonproto.RuntimeCommandResult{Status: "failed", Error: "load test does not execute runtime commands"}
}

func populate(root string, perNode int) {
	if _, err := os.Stat(filepath.Join(root, "server", ".ready")); err != nil {
		log.Fatal("expected disposable bootstrap fixture")
	}
	raw, err := os.ReadFile(filepath.Join(root, "server", "runtime.env"))
	check(err)
	secret := strings.Trim(strings.TrimPrefix(strings.TrimSpace(string(raw)), "LAZ_SECRET_KEY="), "'")
	db, err := store.OpenSQLiteWithAuth(filepath.Join(root, "server", "laz.db"), filepath.Join(root, "server", "auth.db"))
	check(err)
	defer db.Close()
	st, err := store.WrapSecrets(db, secret)
	check(err)
	nodes := st.ListNodes()
	if len(nodes) != 3 {
		log.Fatal("expected three fixture nodes")
	}
	if len(st.ListUsers()) != 0 {
		log.Fatal("populate requires an empty disposable fixture")
	}
	var configs []connection
	for u := 0; u < 100; u++ {
		user, err := st.CreateUser(model.User{Username: fmt.Sprintf("load-user-%03d", u), DisplayName: fmt.Sprintf("Load User %03d", u)})
		check(err)
		for j := u; j < perNode*len(nodes); j += 100 {
			node := nodes[j%len(nodes)]
			b := model.ConnectionBundle{Connection: model.Connection{UserID: user.ID, NodeID: node.ID, Name: fmt.Sprintf("Device-%d", j)}}
			native := ""
			if node.Type == model.NodeTypeNativeHy2 {
				b.Connection.Protocol = model.ProtocolHysteria2
				b.Configs = []model.IssuedConfig{{Kind: model.ConfigHy2URI, Name: "loadtest", Config: "hysteria2://test-only"}}
				password := fmt.Sprintf("test-only-%s-%d", user.ID, j)
				hash := sha256.Sum256([]byte(password))
				b.Hysteria2Material = &model.Hysteria2ConnectionMaterial{Password: password, PasswordHash: hex.EncodeToString(hash[:])}
			} else if node.Type == model.NodeTypeNativeMasque {
				b.Connection.Protocol = model.ProtocolMasque
				b.Configs = []model.IssuedConfig{{Kind: model.ConfigMasqueJSON, Name: "loadtest", Config: "{}"}}
				password := fmt.Sprintf("test-only-%s-%d", user.ID, j)
				hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
				check(err)
				b.MasqueMaterial = &model.MasqueConnectionMaterial{Password: password, PasswordHash: string(hash)}
			} else {
				b.Connection.Protocol = model.ProtocolAmneziaWG
				b.Configs = []model.IssuedConfig{{Kind: model.ConfigAmneziaConf, Name: "loadtest", Config: "[Interface]\n# load simulation"}}
				private, public, err := nativeawg.GenerateKeyPair()
				check(err)
				psk, _, err := nativeawg.GenerateKeyPair()
				check(err)
				b.AmneziaWGMaterial = &model.AmneziaWGConnectionMaterial{ClientPrivateKey: private, ClientPublicKey: public, PresharedKey: psk, AssignedIPv4: fmt.Sprintf("10.8.1.%d", j/len(nodes)+2)}
				native = public
			}
			created, err := st.CreateConnectionBundle(b)
			check(err)
			if native == "" {
				native = created.Connection.ID.String()
			}
			configs = append(configs, connection{ID: created.Connection.ID, Native: native, Node: node.ID, User: user.ID})
		}
	}
	raw, err = json.Marshal(configs)
	check(err)
	check(os.WriteFile(filepath.Join(root, "connections.json"), raw, 0600))
	fmt.Printf("populated 100 users, %d connections\n", len(configs))
}
