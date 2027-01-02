package shoes

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"laz/internal/common/protocol/shoes/config"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	agentcommon "laz/internal/server/agent/common"
	"laz/internal/server/agent/network"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
	"laz/internal/server/storage/transport"
)

// Exercise the saved-only path used by the panel while the host is on maintenance.
func checkDeferredSettings(t *testing.T, ctx context.Context, st *store.SecureStore, protected queue.Store, journal *transport.Store, h SettingsOperation, node, conn util.UUID, docker func(string, string) string) {
	t.Helper()
	client, err := st.GetConnection(conn)
	if err != nil {
		t.Fatal(err)
	}
	settings := operations.SettingsUpdateHandler{ConfigureNetwork: h.PrepareNetwork, Apply: h.Apply, Publish: h.Publish}
	network.Bind(&settings, ddns.New(st), map[model.NodeType]agentcommon.RuntimeRequester{model.NodeTypeNativeShoes: h.Hub})
	lifecycle := &operations.Lifecycle{Store: st, Journal: journal, Settings: settings, CancelPending: journal.CancelNodeCommands,
		Disconnect: func(id util.UUID) {
			if session := h.Hub.Get(id); session != nil {
				session.Close()
			}
		},
		Inspect: func(c context.Context, n model.Node) error {
			_, e := agentcommon.InspectNetwork(c, h.Hub, n.ID, false)
			return e
		},
		Sync: func(c context.Context, n model.Node) error {
			cursor, e := h.Hub.RefreshAuthApplied(c, n.ID, client.UserID)
			if e != nil {
				return e
			}
			_, e = st.FinalizeConnectionsForAuthSnapshot(n.ID, client.UserID, cursor)
			return e
		},
		Load: func(c context.Context, id util.UUID) (operations.SettingsUpdate, error) {
			current, e := st.GetHysteria2NodeConfig(id)
			if e != nil {
				return operations.SettingsUpdate{}, e
			}
			next := current
			next.ConfigVersionMS = max(current.ConfigVersionMS+1, time.Now().UnixMilli())
			p := operations.SettingsUpdate{NodeID: id, Resuming: true, Shoes: &next, PreviousShoes: &current}
			p.Network, e = st.GetNodeNetworkSettings(c, id)
			return p, e
		},
	}
	worker, err := operations.New(protected, journal, queue.ServerActorID, nil)
	if err != nil {
		t.Fatal(err)
	}
	worker.Guard = lifecycle.Guard
	worker.Markers = &operations.RemoteMarkers{Journal: journal, Store: st}
	worker.Register(operations.FinishOperationMarker, worker.Markers)
	for _, step := range operations.ResumeSteps {
		worker.Register(step, lifecycle)
	}
	run, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(run) }()
	defer func() { stop(); <-done }()
	// Do not test just loopback: UFW accepts it even if the public port is closed.
	docker("", `ip netns add consumer
 ip link add test-link type veth peer name client-link
 ip link set client-link netns consumer
 ip link set test-link up
 ip -n consumer link set lo up
 ip -n consumer link set client-link up
 ip addr add 192.0.2.1/30 dev test-link
 ip -n consumer addr add 192.0.2.2/30 dev client-link
 ip -6 addr add 2001:db8:2::1/64 dev test-link nodad
 ip -n consumer -6 addr add 2001:db8:2::2/64 dev client-link nodad`)
	for _, port := range []int{24443, 443} {
		before := docker("", "sha256sum /etc/shoes/config.yaml /etc/ufw/user.rules /etc/ufw/user6.rules")
		if err := lifecycle.Enter(ctx, node); err != nil {
			t.Fatal(err)
		}
		docker("", `for i in $(seq 1 30); do
 test "$(systemctl show -p ActiveState --value shoes)" = inactive && break
 sleep 1
done
test "$(systemctl show -p ActiveState --value shoes)" = inactive
systemctl is-active --quiet lazgate-shoes-agent`)
		for _, choice := range []int{24444, port} {
			prev, e := st.GetHysteria2NodeConfig(node)
			if e != nil {
				t.Fatal(e)
			}
			opts, e := config.Decode([]byte(prev.SettingsJSON))
			if e != nil {
				t.Fatal(e)
			}
			opts.Port = uint16(choice)
			opts.Web.Content = fmt.Sprintf("resume-%d", choice)
			raw, e := json.Marshal(opts)
			if e != nil {
				t.Fatal(e)
			}
			next := prev
			next.EndpointPort = choice
			next.SettingsJSON = string(raw)
			next.UpdatedAt = time.Now().UTC()
			next.ConfigVersionMS = max(next.UpdatedAt.UnixMilli(), prev.ConfigVersionMS+1)
			if why, e := settings.Publish(operations.SettingsUpdate{NodeID: node, Shoes: &next, PreviousShoes: &prev}); e != nil || why != "" {
				t.Fatal(why, e)
			}
		}
		if before != docker("", "sha256sum /etc/shoes/config.yaml /etc/ufw/user.rules /etc/ufw/user6.rules") {
			t.Fatal("host changed in maintenance")
		}
		id, e := lifecycle.Resume(ctx, node, util.New(), "127.0.0.1")
		if e != nil {
			t.Fatal(e)
		}
		for {
			op, e := journal.GetOperation(ctx, id)
			if e != nil {
				t.Fatal(e)
			}
			if op.FinishedAtMS > 0 {
				if op.State != "done" {
					reason := ""
					if len(op.Steps) > 0 {
						reason = op.Steps[len(op.Steps)-1].Reason
					}
					t.Fatalf("resume %s at %s: %v", op.State, op.CurrentStep, reason)
				}
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		c, e := st.GetHysteria2NodeConfig(node)
		if e != nil || c.ConfigVersionMS != c.AppliedConfigVersionMS || c.EndpointPort != port {
			t.Fatal("incorrect applied revision", e)
		}
		if got := docker("", "curl -fsS --cacert /var/lib/shoes/acme/production/test.example.org/test.crt --resolve test.example.org:443:127.0.0.1 https://test.example.org/"); got != fmt.Sprintf("resume-%d", port) {
			t.Fatal("website not updated")
		}
		for _, probe := range []int{443, 24443, 24444} {
			for _, cmd := range []string{"iptables -C ufw-user-input", "ip6tables -C ufw6-user-input"} {
				got := docker("", fmt.Sprintf("if %s -p udp --dport %d -j ACCEPT 2>/dev/null; then echo open; else echo closed; fi", cmd, probe))
				if (got == "open") != (port == probe) {
					t.Errorf("after resume to %d: %s UDP %d is %s", port, cmd, probe, got)
				}
			}
		}
		for _, host := range []string{"192.0.2.1", "[2001:db8:2::1]"} {
			docker("", fmt.Sprintf(`umask 077
 sed 's/127[.]0[.]0[.]1:443/%s:%d/g' /var/tmp/go.yaml >/run/changed.yaml
 ip netns exec consumer timeout 20 /var/tmp/go-client speedtest -c /run/changed.yaml --data-size 131072 --disable-update-check >/run/changed.log 2>&1
 grep 'upload test complete' /run/changed.log
 grep 'download test complete' /run/changed.log`, host, port))
		}
		t.Log("verified deferred changes and Go traffic on", port)
	}
}
