package server

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	cp "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/util"
	"laz/internal/server/storage"
	"laz/internal/server/subscriptions"
)

// Count messages at the panel, without instrumenting the VPN or agent.
type shoesTestMeter struct{ online, heartbeats, usage atomic.Int64 }
type shoesMeterStream struct {
	grpc.ServerStream
	meter *shoesTestMeter
}

func (s *shoesMeterStream) RecvMsg(msg any) error {
	err := s.ServerStream.RecvMsg(msg)
	m, ok := msg.(*cp.AgentMessage)
	if err == nil && ok {
		if m.GetHeartbeat() != nil {
			s.meter.heartbeats.Add(1)
		}
		if m.GetOnlineReport() != nil {
			s.meter.online.Add(1)
		}
		if b := m.GetUsageBatch(); b != nil {
			s.meter.usage.Add(int64(len(b.Records)))
		}
	}
	return err
}
func (m *shoesTestMeter) intercept(srv any, ss grpc.ServerStream, _ *grpc.StreamServerInfo, h grpc.StreamHandler) error {
	return h(srv, &shoesMeterStream{ss, m})
}

// Read service CPU (including subprocesses) from the kernel's cgroup v2
// counters. The sampler and stock client belong to separate cgroups.
const shoesSample = `
python3 - <<'PY'
import json,pathlib,subprocess,time
services=['shoes','lazgate-shoes-agent']
def unit(name,key):
    return subprocess.check_output(['systemctl','show','-p',key,'--value',name],text=True).strip()
def cpu(name):
    group=pathlib.Path('/sys/fs/cgroup')/unit(name,'ControlGroup').lstrip('/')
    return int(dict(line.split() for line in (group/'cpu.stat').read_text().splitlines())['usage_usec'])
def rss(pid):
    return int(next(line.split()[1] for line in pathlib.Path('/proc',pid,'status').read_text().splitlines() if line.startswith('VmRSS:')))
data={name:dict(pid=unit(name,'MainPID'),cpu=cpu(name),rss_kib=0) for name in services}
start=time.monotonic()
for i in range(66):
    time.sleep(max(0,start+i-time.monotonic()))
    for v in data.values():
        v['rss_kib']=max(v['rss_kib'],rss(v['pid']))
elapsed=time.monotonic()-start
for name,v in data.items():
    assert unit(name,'MainPID')==v.pop('pid')
    v['cpu_us']=cpu(name)-v.pop('cpu')
print(json.dumps(dict(seconds=round(elapsed,3),services=data)))
PY`

func (m *shoesTestMeter) measure(t *testing.T, ctx context.Context, st *store.SecureStore, node, policy util.UUID, request func(string, string, any, string, int, any), docker func(string, string) (string, error)) {
	t.Helper()
	var users []util.UUID
	sample := func() {
		t.Helper()
		raw, err := docker("", "curl -fsS --unix-socket /run/shoes/management.sock http://localhost/stats")
		var snapshot struct {
			Users []struct {
				Connections int
				TX, RX      int64
			}
		}
		if err != nil || json.Unmarshal([]byte(raw), &snapshot) != nil || snapshot.Users == nil || len(snapshot.Users) != len(users) {
			t.Fatal("unexpected set of counters at idle")
		}
		for _, u := range snapshot.Users {
			if u.Connections != 0 || u.RX != 131072 || u.TX != 131072 {
				t.Fatal("expected disconnected users with balanced totals")
			}
		}
		a, b, c := m.online.Load(), m.heartbeats.Load(), m.usage.Load()
		body, err := docker("", shoesSample)
		if err != nil || !json.Valid([]byte(body)) {
			t.Fatal("service accounting unavailable", err)
		}
		online, heartbeats, usage := m.online.Load()-a, m.heartbeats.Load()-b, m.usage.Load()-c
		t.Logf("idle users=%d online_reports=%d heartbeats=%d usage_records=%d %s", len(users), online, heartbeats, usage, body)
		if online < 2 || heartbeats < 1 || usage != 0 {
			t.Fatal("expected live telemetry without extra traffic")
		}
	}
	sample()
	var profiles []string
	for i := 0; i < 16; i++ {
		var user struct {
			User    struct{ ID util.UUID }
			Results []struct{ Connection struct{ ID util.UUID } }
		}
		request("POST", "/enrollments", map[string]any{"username": fmt.Sprintf("meter-%02d", i), "connection_name": "test", "node_ids": []util.UUID{node}, "policy_ids": []util.UUID{policy}}, "", 201, &user)
		if len(user.Results) != 1 {
			t.Fatal("connection not provisioned")
		}
		p, err := subscriptions.NewExporter(st).Build(user.User.ID, user.Results[0].Connection.ID, "hy2-uri", "")
		if err != nil {
			t.Fatal("profile unavailable")
		}
		users = append(users, user.User.ID)
		profiles = append(profiles, p.Body)
	}
	data, err := json.Marshal(profiles)
	if err != nil {
		t.Fatal(err)
	}
	start := m.usage.Load()
	_, err = docker(string(data), `umask 077
cat >/run/meter.json
python3 - <<'PY'
from pathlib import Path
import json,subprocess,tempfile
base=json.loads(Path('/var/tmp/profile.yaml').read_bytes())
with tempfile.TemporaryDirectory() as root:
    for uri in json.loads(Path('/run/meter.json').read_bytes()):
        base['server']=uri
        path=Path(root)/'client.yaml'
        path.write_text(json.dumps(base))
        subprocess.run(['/var/tmp/go-client','speedtest','-c',path,'--disable-update-check','--data-size','131072'],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,check=True,timeout=12)
PY
rm /run/meter.json`)
	if err != nil {
		t.Fatal("test transfer failed", err)
	}
	verify := func() bool {
		now := time.Now()
		counts, err := st.UserTrafficTotalsFor(now.Add(-time.Hour).UnixMilli(), now.UnixMilli(), users)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range users {
			got := counts[id].AllTimeBytes
			if got > 262144 {
				t.Fatal("double charge")
			}
			if got != 262144 {
				return false
			}
		}
		return true
	}
	deadline := time.Now().Add(80 * time.Second)
	for !verify() {
		if ctx.Err() != nil || time.Now().After(deadline) {
			t.Fatal("missing user traffic")
		}
		time.Sleep(time.Second)
	}
	t.Log("verified 16 individual totals, usage records", m.usage.Load()-start)
	sample()
	if !verify() {
		t.Fatal("traffic changed at idle")
	}
}
