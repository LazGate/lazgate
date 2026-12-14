package cascade

import (
	"context"

	"encoding/base64"
	"encoding/json"
	"errors"
	"laz/internal/common/firewall"
	"laz/internal/server/agent/enrollment"
	"strings"
	"testing"
	"time"

	masqueConfig "laz/internal/common/protocol/masque/config"
	"laz/internal/common/util"
	domain "laz/internal/server/agent/common/cascade"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
	"laz/internal/server/common/connections"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

func TestCascadeLifecycleAllProtocols(t *testing.T) {
	for _, typ := range []model.NodeType{model.NodeTypeNativeHy2, model.NodeTypeNativeAmneziaWG, model.NodeTypeNativeMasque} {
		t.Run(string(typ), func(t *testing.T) {
			ctx := context.Background()
			raw, e := store.OpenSQLite(t.TempDir() + "/main.db")
			if e != nil {
				t.Fatal(e)
			}
			defer raw.Close()
			st, e := store.WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
			if e != nil {
				t.Fatal(e)
			}
			create := func(name string, kind model.NodeType, subnet string) model.Node {
				n, e := st.CreateNode(model.Node{Name: name, Type: kind})
				if e != nil {
					t.Fatal(e)
				}
				if _, e = st.CreateNodeInstance(model.NodeInstance{NodeID: n.ID, Host: name, SSHUser: "root"}); e != nil {
					t.Fatal(e)
				}
				if kind == model.NodeTypeNativeHy2 {
					_, e = st.CreateHysteria2NodeConfig(model.Hysteria2NodeConfig{NodeID: n.ID, EndpointHost: name + ".example.com", EndpointPort: 443, SettingsJSON: `{"quic":{"maxIdleTimeout":"42s"}}`})
				}
				if kind == model.NodeTypeNativeAmneziaWG {
					_, e = st.CreateAmneziaWGNodeConfig(model.AmneziaWGNodeConfig{NodeID: n.ID, EndpointHost: name + ".example.com", EndpointPort: 51820, ServerPrivateKey: "private", ServerPublicKey: "public", ServerIPv4: subnet + "1", ClientIPv4CIDR: subnet + "0/24", FirstClientIPv4: subnet + "2", LastClientIPv4: subnet + "254", HeaderProtectionKey: base64.StdEncoding.EncodeToString(make([]byte, 32)), JC: 4, JMin: 40, JMax: 70, S1: 12, S2: 12, S3: 12, S4: 12, H1: "1", H2: "2", H3: "3", H4: "4", PersistentKeepalive: 25})
				}
				if kind == model.NodeTypeNativeMasque {
					raw, _ := json.Marshal(masqueConfig.Defaults())
					_, e = st.CreateMasqueNodeConfig(model.MasqueNodeConfig{NodeID: n.ID, EndpointHost: name + ".example.com", SettingsJSON: string(raw)})
				}
				if e != nil {
					t.Fatal(e)
				}
				return n
			}
			a := create("source", typ, "10.8.1.")
			exitType := model.NodeTypeNativeAmneziaWG
			if typ == model.NodeTypeNativeHy2 {
				exitType = typ
			}
			b := create("exit", exitType, "10.9.1.")
			hosta, hostb := util.New(), util.New()
			failVerify := false
			restored := false
			var neighbor model.Node
			var scripts []string
			registerCascade := uninstall.PrepareScript(uninstall.Cascade)
			registered := false
			svc := &Service{Store: st, Connections: connections.New(st, enrollment.Adapters(st, func() (string, error) { return "test-password", nil }))}
			svc.ReserveNodes = func(context.Context, util.UUID, []util.UUID) error { return nil }
			svc.Execute = func(_ context.Context, id util.UUID, script string) (string, error) {
				if n, e := st.GetNode(id); e != nil || n.Status == model.StatusMaintenance {
					t.Fatalf("SSH to unavailable participant %s: %v", id, e)
				}
				scripts = append(scripts, script)
				if strings.Contains(script, "cat /etc/machine-id") && strings.Contains(script, "lazgate-uninstaller.") {
					t.Fatal("host discovery must not register installation intent")
				}
				if strings.Contains(script, registerCascade) {
					if (id != a.ID && id != neighbor.ID) || typ == model.NodeTypeNativeHy2 {
						t.Fatal("standalone cascade registered on the wrong host")
					}
					registered = true
				}
				if strings.Contains(script, " cascade-settings-arm ") {
					owner := uninstall.Cascade
					if typ == model.NodeTypeNativeHy2 {
						owner = uninstall.Hysteria
					}
					if !strings.Contains(script, uninstall.PrepareScript(owner)) {
						t.Fatal("incorrect settings recovery owner")
					}
				}
				if strings.HasSuffix(script, firewall.InspectUFWPolicy) {
					return "UFW: absent\n", nil
				}
				if strings.Contains(script, " cascade-settings-arm ") {
					return "LAZGATE_SETTINGS pending\n", nil
				}
				if strings.Contains(script, " cascade-settings-abort ") {
					return "LAZGATE_SETTINGS rolled-back\n", nil
				}
				if strings.Contains(script, "cat /etc/machine-id") {
					h := hosta
					if id == b.ID {
						h = hostb
					}
					return h.String() + "\n012345678901234567890123456789ab\n", nil
				}
				if strings.Contains(script, "cat /etc/hysteria/config.yaml") {
					return "auth:\n  type: password\n  password: example\n", nil
				}
				if strings.Contains(script, "cp -Pp \"$backup/") {
					restored = true
				}
				if failVerify && (strings.Contains(script, "timeout 25 hysteria") || strings.Contains(script, "latest-handshakes") || strings.Contains(script, "# Verify cascade routing") || strings.Contains(script, "ip -4 rule show")) {
					failVerify = false
					return "", errors.New("test handshake failure")
				}
				return "", nil
			}
			run := func(p operations.CascadeUpdate) operations.CascadeUpdate {
				msg := p.Message(operations.CascadePrepare)
				for step := 0; step < 40; step++ {
					// Recreate the handler for every step, exercising serialized state.
					r, e := (operations.CascadeHandler{Runtime: svc}).Handle(ctx, msg)
					if e != nil {
						t.Fatal(e)
					}
					if e = json.Unmarshal(msg.Payload, &p); e != nil {
						t.Fatal(e)
					}
					if !r.RetryAt.IsZero() {
						for _, c := range st.ListConnections() {
							if _, e = st.FinalizeConnectionsForAuthSnapshot(c.NodeID, c.UserID, time.Now().Add(time.Minute).UnixMilli()); e != nil {
								t.Fatal(e)
							}
						}
						continue
					}
					if len(r.Next) == 0 {
						if r.Status == "failed" {
							t.Fatalf("failed at %s: %s", msg.Type, r.PublicReason)
						}
						return p
					}
					msg = r.Next[0]
				}
				t.Fatal("operation did not finish")
				return p
			}
			createRequest := NewRequest(a.ID, b.ID, util.New(), domain.Policy{Default: domain.Tunnel}, "apply")
			createRequest.CascadeID = util.New()
			createRequest.Name = "Entry to exit"
			first := run(createRequest)
			if registered != (typ != model.NodeTypeNativeHy2) {
				t.Fatal("standalone cascade registration does not match the transport")
			}
			if typ == model.NodeTypeNativeHy2 && !strings.Contains(strings.Join(scripts, "\n"), "maxIdleTimeout: 42s") {
				t.Fatal("initial cascade did not inherit exit QUIC settings")
			}
			state, e := raw.CascadeState(ctx)
			if e != nil || len(state.Links) != 1 || len(state.Memberships) != 1 {
				t.Fatal(state, e)
			}
			if typ == model.NodeTypeNativeMasque {
				plans, err := svc.ReinstallationPlans(ctx, a.ID, util.New())
				if err != nil || len(plans) != 1 {
					t.Fatal(plans, err)
				}
				if plans[0].Plan.CreateLink {
					t.Fatal("restoration created a new link")
				}
				start := len(scripts)
				if err = svc.ApplyTunnel(ctx, plans[0]); err != nil {
					t.Fatal(err)
				}
				found := false
				for _, script := range scripts[start:] {
					if strings.Contains(script, "dkms") {
						found = true
					}
				}
				if !found {
					t.Fatal("existing cascade restoration skipped Amnezia dependencies")
				}
				execute := svc.Execute
				var staged []string
				svc.Execute = func(_ context.Context, _ util.UUID, script string) (string, error) {
					staged = append(staged, script)
					if script == firewall.InspectUFWPolicy {
						return "UFW: absent\n", nil
					}
					return "LAZGATE_STAGE_V1\ndone\n1\nboot\nkernel\naction\nunknown\n", nil
				}
				err = svc.ApplyTunnel(provisioning.WithStages(ctx, util.New(), util.UUID{}), plans[0])
				svc.Execute = execute
				if err != nil {
					t.Fatal(err)
				}
				joined := strings.Join(staged, "\n")
				for _, stage := range []string{"dependencies", "install"} {
					if !strings.Contains(joined, "cascade-amnezia-"+stage) {
						t.Fatalf("missing component stage namespace: %s", stage)
					}
				}

			}
			if err := st.TransitionNodeStatus(b.ID, model.StatusActive, model.StatusMaintenance); err != nil {
				t.Fatal(err)
			}
			plans, err := svc.ReinstallationPlans(ctx, a.ID, util.New())
			if err != nil || len(plans) != 1 || !plans[0].ExitMaintenance {
				t.Fatalf("restoration lost exit maintenance: %+v %v", plans, err)
			}
			if err := st.TransitionNodeStatus(b.ID, model.StatusMaintenance, model.StatusResuming); err != nil {
				t.Fatal(err)
			}
			if err := st.TransitionNodeStatus(b.ID, model.StatusResuming, model.StatusActive); err != nil {
				t.Fatal(err)
			}
			old := state.Links[0]
			if state.Memberships[0].ID != createRequest.CascadeID || state.Memberships[0].Name != createRequest.Name || state.Memberships[0].CreatedAtMS == 0 {
				t.Fatal("cascade identity was not saved", state.Memberships)
			}
			edit := NewRequest(a.ID, b.ID, util.New(), domain.Policy{Default: domain.Tunnel, Rules: []domain.Rule{{Kind: domain.Network, Action: domain.Direct, Values: []string{"192.0.2.0/24"}}}}, "apply")
			edit.CascadeID = createRequest.CascadeID
			edit.Name = "Renamed cascade"
			run(edit)
			state, e = raw.CascadeState(ctx)
			if e != nil || state.Memberships[0].ID != createRequest.CascadeID || state.Memberships[0].Name != "Renamed cascade" || len(state.Memberships[0].Policy.Rules) != 1 {
				t.Fatal("edit was not applied", state, e)
			}
			u, e := st.GetUser(old.UserID)
			if e != nil || !u.System {
				t.Fatal("missing system user", u, e)
			}
			if _, e = st.CreateUserPortalToken(model.UserPortalToken{UserID: u.ID}); e == nil {
				t.Fatal("system user obtained portal")
			}
			scripts = nil
			rotated := run(NewRequest(a.ID, b.ID, util.New(), domain.Policy{}, "rotate"))
			if !rotated.UpdateTunnel || rotated.UpdateRouting {
				t.Fatal("rotation changed routing", rotated.PlannedSteps())
			}
			if exitType == model.NodeTypeNativeAmneziaWG && !strings.Contains(strings.Join(scripts, "\n"), "--keep-guard-on-error reapply") {
				t.Fatal("rotation skipped MTU/MSS reconciliation")
			}
			for _, script := range scripts {
				for _, path := range []string{"cat /etc/hysteria/config.yaml", " > '/etc/hysteria/config.yaml'", "/etc/lazgate-cascade/conf.json", "/countries/", "cascade-routing.json"} {
					if strings.Contains(script, path) {
						t.Fatalf("rotation touched routing: %s", path)
					}
				}
			}
			state, e = raw.CascadeState(ctx)
			if e != nil || state.Links[0].ConnectionID == old.ConnectionID {
				t.Fatal("rotation not published", state, e)
			}
			c, e := st.GetConnection(old.ConnectionID)
			if e != nil || c.DesiredStatus != model.ConnectionStatusDeleted {
				t.Fatal("old credential retained", c, e)
			}
			settings := operations.SettingsUpdate{OperationID: util.New(), NodeID: b.ID}
			if exitType == model.NodeTypeNativeHy2 {
				before, e := st.GetHysteria2NodeConfig(b.ID)
				if e != nil {
					t.Fatal(e)
				}
				// A server-only change must not restart any related tunnel.
				unrelated := before
				unrelated.SettingsJSON = `{"quic":{"maxIdleTimeout":"42s","maxIncomingStreams":4096}}`
				noChange := operations.SettingsUpdate{OperationID: util.New(), NodeID: b.ID, Hysteria: &unrelated, PreviousHysteria: &before}
				if err := svc.PrepareSettings(ctx, &noChange); err != nil || len(noChange.Related) != 0 {
					t.Fatalf("unrelated change planned tunnel update: %v", err)
				}
				for _, change := range []string{
					`{"quic":{"initStreamReceiveWindow":4194304,"maxIdleTimeout":"42s"}}`,
					`{"quic":{"maxStreamReceiveWindow":16777216,"maxIdleTimeout":"42s"}}`,
					`{"quic":{"initConnReceiveWindow":16777216,"maxIdleTimeout":"42s"}}`,
					`{"quic":{"maxConnReceiveWindow":33554432,"maxIdleTimeout":"42s"}}`,
					`{"quic":{"maxIdleTimeout":"60s"}}`,
					`{"quic":{"maxIdleTimeout":"42s","disablePathMTUDiscovery":true}}`,
					`{"quic":{"maxIdleTimeout":"42s"},"congestion":{"type":"reno"}}`,
					`{"quic":{"maxIdleTimeout":"42s"},"congestion":{"bbrProfile":"aggressive"}}`,
				} {
					changed := before
					changed.SettingsJSON = change
					plan := operations.SettingsUpdate{OperationID: util.New(), NodeID: b.ID, Hysteria: &changed, PreviousHysteria: &before}
					if err := svc.PrepareSettings(ctx, &plan); err != nil || len(plan.Related) != 1 || !plan.Related[0].UpdateTunnel || plan.Related[0].UpdateRouting {
						t.Fatalf("incorrect tunnel plan for %s: %v", change, err)
					}
				}
				after := before
				after.EndpointPort++
				after.SettingsJSON = `{"quic":{"maxIdleTimeout":"55s"},"congestion":{"bbrProfile":"aggressive"}}`
				settings.Hysteria, settings.PreviousHysteria = &after, &before
			} else {
				before, e := st.GetAmneziaWGNodeConfig(b.ID)
				if e != nil {
					t.Fatal(e)
				}
				after := before
				after.EndpointPort++
				after.MTU = 1380
				after.H1 = "7"
				settings.Amnezia, settings.PreviousAmnezia = &after, &before
			}
			scripts = nil
			if e = svc.PrepareSettings(ctx, &settings); e != nil {
				t.Fatal(e)
			}
			if len(settings.Related) != 1 || !settings.Related[0].UpdateTunnel || settings.Related[0].UpdateRouting {
				t.Fatal("exit change plan", settings.Related)
			}
			if e = svc.RelatedSettingsRecovery(ctx, settings, "arm"); e != nil {
				t.Fatal(e)
			}
			for _, step := range []string{operations.SettingsTunnelApply, operations.SettingsTunnelVerify, operations.SettingsRollback, operations.SettingsCascadeCleanup} {
				if step == operations.SettingsRollback {
					if e = svc.RelatedSettingsRecovery(ctx, settings, "abort"); e != nil {
						t.Fatal(e)
					}
				}
				if e = svc.RelatedSettings(ctx, settings, step); e != nil {
					t.Fatal(step, e)
				}
			}
			if exitType == model.NodeTypeNativeHy2 {
				applied := strings.Join(scripts, "\n")
				if !strings.Contains(applied, "maxIdleTimeout: 55s") || !strings.Contains(applied, "bbrProfile: aggressive") {
					t.Fatal("tunnel update used stale exit settings")
				}
			}
			if exitType == model.NodeTypeNativeAmneziaWG && !strings.Contains(strings.Join(scripts, "\n"), "--keep-guard-on-error reapply") {
				t.Fatal("exit settings skipped dependent MTU/MSS reconciliation")
			}
			for _, script := range scripts {
				if strings.Contains(script, " > '/etc/lazgate-cascade/conf.json'") || strings.Contains(script, "cat /etc/hysteria/config.yaml") {
					t.Fatal("exit tunnel update/rollback touched routing")
				}
			}
			entrySettings := operations.SettingsUpdate{OperationID: util.New(), NodeID: a.ID}
			if e = svc.PrepareSettings(ctx, &entrySettings); e != nil {
				t.Fatal(e)
			}
			if len(entrySettings.Related) != 1 || entrySettings.Related[0].UpdateTunnel || !entrySettings.Related[0].UpdateRouting {
				t.Fatal("entry change plan", entrySettings.Related)
			}
			failVerify = true
			run(NewRequest(a.ID, b.ID, util.New(), domain.Policy{Default: domain.Direct}, "apply"))
			state, e = raw.CascadeState(ctx)
			if e != nil || !restored || state.Memberships[0].Policy.Default != domain.Tunnel {
				t.Fatal("rollback did not preserve route", state, e)
			}
			if state.Memberships[0].ID != createRequest.CascadeID || state.Memberships[0].Name != "Renamed cascade" || len(state.Memberships[0].Policy.Rules) != 1 {
				t.Fatal("rollback lost cascade metadata", state)
			}

			if typ != model.NodeTypeNativeHy2 {
				other := model.NodeTypeNativeMasque
				if typ == other {
					other = model.NodeTypeNativeAmneziaWG
				}
				neighbor = create("neighbor", other, "10.8.1.")
				run(NewRequest(neighbor.ID, b.ID, util.New(), domain.Policy{Default: domain.Direct}, "apply"))
				shared, e := raw.CascadeState(ctx)
				if e != nil || len(shared.Links) != 1 || len(shared.Memberships) != 2 || shared.Links[0].ConnectionID != state.Links[0].ConnectionID {
					t.Fatal("colocated VPN did not reuse tunnel", shared, e)
				}
				settings.OperationID = util.New()
				if e = svc.PrepareSettings(ctx, &settings); e != nil {
					t.Fatal(e)
				}
				if len(settings.Related) != 1 {
					t.Fatal("shared tunnel planned twice", len(settings.Related))
				}
			}
			previousExit := b
			b = create("replacement", exitType, "10.10.1.")
			move := NewRequest(a.ID, b.ID, util.New(), state.Memberships[0].Policy, "apply")
			move.CascadeID = createRequest.CascadeID
			move.Name = "Renamed cascade"
			failVerify = true
			run(move)
			unchanged, e := raw.CascadeState(ctx)
			if e != nil || unchanged.Links[0].ExitNodeID != previousExit.ID {
				t.Fatal("failed exit change was not restored", unchanged, e)
			}
			move.OperationID = util.New()
			run(move)
			moved, e := raw.CascadeState(ctx)
			if e != nil || len(moved.Links) != 1 || moved.Links[0].ExitNodeID != b.ID || moved.Links[0].UserID != old.UserID {
				t.Fatal("exit change failed", moved, e)
			}
			for _, c := range st.ListConnections() {
				if c.NodeID == previousExit.ID && c.UserID == old.UserID && c.DesiredStatus != model.ConnectionStatusDeleted {
					t.Fatal("old exit credential remains active")
				}
			}
			maintain := func(id util.UUID, from, to model.Status) {
				t.Helper()
				if from == model.StatusMaintenance && to == model.StatusActive {
					if e := st.TransitionNodeStatus(id, from, model.StatusResuming); e != nil {
						t.Fatal(e)
					}
					from = model.StatusResuming
				}
				if e := st.TransitionNodeStatus(id, from, to); e != nil {
					t.Fatal(e)
				}
			}
			maintain(a.ID, model.StatusActive, model.StatusMaintenance)
			if !neighbor.ID.IsZero() {
				before, e := raw.CascadeState(ctx)
				if e != nil {
					t.Fatal(e)
				}
				failVerify = true
				run(NewRequest(a.ID, b.ID, util.New(), domain.Policy{}, "rotate"))
				after, e := raw.CascadeState(ctx)
				if e != nil || after.Links[0].ConnectionID != before.Links[0].ConnectionID {
					t.Fatal("mixed maintenance rollback changed credentials", e)
				}
			}
			sharedRotation := run(NewRequest(a.ID, b.ID, util.New(), domain.Policy{}, "rotate"))
			if neighbor.ID.IsZero() {
				if !sharedRotation.Deferred {
					t.Fatal("offline source delivered rotation")
				}
			} else {
				if sharedRotation.Deferred || sharedRotation.ExecutionNodeID != neighbor.ID {
					t.Fatal("active neighbor not selected")
				}
				maintain(neighbor.ID, model.StatusActive, model.StatusMaintenance)
			}
			maintain(b.ID, model.StatusActive, model.StatusMaintenance)
			scripts = nil
			offlineRotation := run(NewRequest(a.ID, b.ID, util.New(), domain.Policy{}, "rotate"))
			if !offlineRotation.Deferred || !offlineRotation.ExitMaintenance || len(scripts) != 0 {
				t.Fatal("offline rotation sent SSH", scripts)
			}
			previousOffline := b
			b = create("offline-exit", exitType, "10.12.1.")
			maintain(b.ID, model.StatusActive, model.StatusMaintenance)
			scripts = nil
			offlineMove := run(NewRequest(a.ID, b.ID, util.New(), moved.Memberships[0].Policy, "apply"))
			if !offlineMove.Deferred || len(scripts) != 0 {
				t.Fatal("offline exit change sent SSH")
			}
			state, e = raw.CascadeState(ctx)
			if e != nil || state.Links[0].ExitNodeID != b.ID {
				t.Fatal("offline exit not saved", e)
			}
			for _, c := range st.ListConnections() {
				if c.NodeID == previousOffline.ID && c.DesiredStatus != model.ConnectionStatusDeleted {
					t.Fatal("offline previous credential not revoked")
				}
			}
			// A new host is verified when it returns, not by contacting it offline.
			maintain(b.ID, model.StatusMaintenance, model.StatusResuming)
			freshB, _ := st.GetNode(b.ID)
			if e = svc.PrepareResume(ctx, freshB); e != nil {
				t.Fatal(e)
			}
			if e = svc.Reapply(ctx, freshB); e != nil {
				t.Fatal(e)
			}
			maintain(b.ID, model.StatusResuming, model.StatusMaintenance)
			scripts = nil
			run(NewRequest(a.ID, b.ID, util.New(), domain.Policy{}, "detach"))
			if len(scripts) != 0 {
				t.Fatal("offline detach sent SSH")
			}
			maintain(a.ID, model.StatusMaintenance, model.StatusResuming)
			freshA, _ := st.GetNode(a.ID)
			if e = svc.PrepareResume(ctx, freshA); e != nil {
				t.Fatal(e)
			}
			if !strings.Contains(strings.Join(scripts, "\n"), "rm -f") {
				t.Fatal("resume did not clean obsolete resources")
			}
			if !neighbor.ID.IsZero() {
				shared, e := raw.CascadeState(ctx)
				if e != nil || len(shared.Links) != 1 || len(shared.Memberships) != 1 {
					t.Fatal("detaching one VPN destroyed shared link", shared, e)
				}
				maintain(neighbor.ID, model.StatusMaintenance, model.StatusActive)
				scripts = nil
				if e = svc.Reapply(ctx, freshA); e != nil {
					t.Fatal(e)
				}
				if strings.Contains(strings.Join(scripts, "\n"), "disable --now awg-quick@lz-awg-out") {
					t.Fatal("resume removed neighbor's shared tunnel")
				}
				maintain(neighbor.ID, model.StatusActive, model.StatusMaintenance)
				run(NewRequest(neighbor.ID, b.ID, util.New(), domain.Policy{}, "detach"))
			}
			if e = svc.Reapply(ctx, freshA); e != nil {
				t.Fatal(e)
			}
			state, e = raw.CascadeState(ctx)
			if e != nil || len(state.Links) != 0 || len(state.Memberships) != 0 {
				t.Fatal("detach left a link", state, e)
			}
			u, e = st.GetUser(old.UserID)
			if e != nil || u.Status != model.UserStatusDeleted || !u.System {
				t.Fatal("unused system user was not retired", u, e)
			}
			maintain(a.ID, model.StatusResuming, model.StatusMaintenance)
			newTunnel := NewRequest(a.ID, b.ID, util.New(), domain.Policy{Default: domain.Tunnel}, "apply")
			if e = svc.Prepare(ctx, &newTunnel); e == nil {
				t.Fatal("new tunnel accepted during maintenance")
			}
			_ = first
			_ = rotated
		})
	}
}

func TestOverlappingNetworks(t *testing.T) {
	for _, tt := range []struct {
		a, b    string
		overlap bool
	}{
		{"10.8.1.0/24", "10.8.0.0/16", true},
		{"10.8.0.0/16", "10.8.1.0/24", true},
		{"10.8.1.0/24", "10.8.2.0/24", false},
		{"fd00::/64", "fd00::/48", true},
	} {
		if got := overlappingNetworks(tt.a, tt.b); got != tt.overlap {
			t.Fatalf("%s / %s: %v", tt.a, tt.b, got)
		}
	}
}
