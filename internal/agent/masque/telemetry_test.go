package masque

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	common "laz/internal/agent/common"
	"laz/internal/agent/masque/native"
	agentstore "laz/internal/agent/store"
	"laz/internal/common/protocol"
	masqueconfig "laz/internal/common/protocol/masque/config"
	"laz/internal/common/util"
)

func TestCombinedAccountingSnapshot(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	st, err := agentstore.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id := util.New()
	if err := st.UpsertAuthUser(ctx, agentstore.AuthUser{ConnectionID: id, NativeAuthID: id.String()}); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/readyz":
			w.WriteHeader(http.StatusOK)
		case "/stats":
			calls.Add(1)
			fmt.Fprintf(w, `{"instance_id":"11111111-1111-4111-8111-111111111111","traffic":[{"id":%q,"rx_bytes":123,"tx_bytes":456}],"online":[%q]}`, id.String(), id.String())
		default:
			t.Error("unexpected request", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := native.New(native.Options{StatsURL: server.URL, Integration: masqueconfig.Integration{HealthAddress: server.Listener.Addr().String()}})
	defer client.Close()
	collector := common.NewTelemetryCollector(telemetrySource{client}, common.UUIDAuthLookup{})
	snapshot := collector.Collect(ctx)
	if snapshot.TrafficError != nil || snapshot.OnlineError != nil || calls.Load() != 1 {
		t.Fatal(snapshot, calls.Load())
	}
	if snapshot.Traffic.InvocationID != "11111111111141118111111111111111" || len(snapshot.Traffic.Records) != 1 || snapshot.Traffic.Records[0].RXBytes != 123 || snapshot.Traffic.Records[0].TXBytes != 456 {
		t.Fatal(snapshot.Traffic)
	}
	if snapshot.Online == nil || len(snapshot.Online.Connections) != 1 || snapshot.Online.Connections[0].Count != 1 || protocol.UUIDValue(snapshot.Online.Connections[0].ConnectionId) != id {
		t.Fatal(snapshot.Online)
	}
	server.Close()
	failureCtx, stopFailure := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stopFailure()
	failed := collector.Collect(failureCtx)
	if failed.TrafficError == nil || failed.OnlineError == nil || failed.Online != nil || len(failed.Traffic.Records) != 0 {
		t.Fatal("failed request accepted", failed)
	}
}
