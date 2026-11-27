package common

import (
	"context"
	"errors"
	agentstore "laz/internal/agent/store"
	"laz/internal/common/util"
	"testing"
	"time"
)

type testTelemetrySource struct {
	calls  int
	result NativeTelemetry
}

func (s *testTelemetrySource) ReadTelemetry(context.Context, time.Time) NativeTelemetry {
	s.calls++
	return s.result
}

type testAuthLookup struct {
	calls map[string]int
	err   error
}

func (l testAuthLookup) GetConnectionIDByNativeAuthID(_ context.Context, id string) (util.UUID, error) {
	l.calls[id]++
	if l.err != nil {
		return util.UUID{}, l.err
	}
	if id == "known" {
		return util.MustParse("636f6e6e-6563-7469-6f6e-000000000000"), nil
	}
	return util.UUID{}, agentstore.ErrNotFound
}
func TestTelemetrySharesCollectionAndLookup(t *testing.T) {
	source := &testTelemetrySource{result: NativeTelemetry{Traffic: []NativeTrafficRecord{{NativeAuthID: "known", RXBytes: 2, TXBytes: 3}, {NativeAuthID: "unknown", RXBytes: 100}}, Online: []NativeOnlineRecord{{NativeAuthID: "known", Count: 2}, {NativeAuthID: "unknown", Count: 1}}}}
	lookup := testAuthLookup{calls: map[string]int{}}
	result := NewTelemetryCollector(source, lookup).Collect(context.Background())
	if source.calls != 1 || lookup.calls["known"] != 1 || lookup.calls["unknown"] != 1 {
		t.Fatalf("calls: %d %v", source.calls, lookup.calls)
	}
	if result.TrafficError != nil || result.OnlineError != nil || len(result.Traffic.Records) != 1 || result.Traffic.Records[0].ConnectionID != util.MustParse("636f6e6e-6563-7469-6f6e-000000000000") {
		t.Fatalf("traffic: %+v", result)
	}
	if len(result.Online.Connections) != 2 || result.Online.Connections[1].ConnectionId != nil || result.Online.Connections[1].NativeAuthId != "unknown" {
		t.Fatalf("online: %+v", result.Online)
	}
	if result.Traffic.CollectedMS != result.Online.AtMs {
		t.Fatal("different collection timestamps")
	}
}
func TestTelemetryPartialFailureDoesNotDiscardOtherReport(t *testing.T) {
	source := &testTelemetrySource{result: NativeTelemetry{TrafficError: errors.New("traffic failed"), Online: []NativeOnlineRecord{{NativeAuthID: "unknown", Count: 1}}}}
	result := NewTelemetryCollector(source, testAuthLookup{calls: map[string]int{}}).Collect(context.Background())
	if result.TrafficError == nil || result.Online == nil || len(result.Online.Connections) != 1 {
		t.Fatalf("snapshot: %+v", result)
	}
}
func TestTelemetryDatabaseFailureIsNotUnknownIdentity(t *testing.T) {
	source := &testTelemetrySource{result: NativeTelemetry{Traffic: []NativeTrafficRecord{{NativeAuthID: "known"}}, Online: []NativeOnlineRecord{{NativeAuthID: "known", Count: 1}}}}
	result := NewTelemetryCollector(source, testAuthLookup{calls: map[string]int{}, err: errors.New("db failed")}).Collect(context.Background())
	if result.TrafficError == nil || result.OnlineError == nil || result.Online != nil {
		t.Fatalf("snapshot: %+v", result)
	}
}

type testBatchAuthLookup struct {
	testAuthLookup
	batches  [][]string
	batchErr error
}

func (l *testBatchAuthLookup) GetConnectionIDsByNativeAuthIDs(_ context.Context, ids []string) (map[string]util.UUID, error) {
	l.batches = append(l.batches, append([]string(nil), ids...))
	return map[string]util.UUID{"known": util.MustParse("636f6e6e-6563-7469-6f6e-000000000000")}, l.batchErr
}

func TestTelemetryOptionalBatchLookup(t *testing.T) {
	for _, fail := range []bool{false, true} {
		lookup := &testBatchAuthLookup{testAuthLookup: testAuthLookup{calls: map[string]int{}}}
		if fail {
			lookup.batchErr = errors.New("batch failed")
		}
		source := &testTelemetrySource{result: NativeTelemetry{
			Traffic: []NativeTrafficRecord{{NativeAuthID: "known", RXBytes: 3}, {NativeAuthID: "unknown"}},
			Online:  []NativeOnlineRecord{{NativeAuthID: "known", Count: 1}, {NativeAuthID: "unknown", Count: 2}, {NativeAuthID: "ignored", Count: 0}},
		}}
		got := NewTelemetryCollector(source, lookup).Collect(context.Background())
		if len(lookup.calls) != 0 || len(lookup.batches) != 1 || len(lookup.batches[0]) != 2 {
			t.Fatalf("lookups: %+v", lookup)
		}
		if fail {
			if got.TrafficError == nil || got.OnlineError == nil || got.Online != nil {
				t.Fatalf("failed batch: %+v", got)
			}
		} else if got.TrafficError != nil || got.OnlineError != nil || len(got.Traffic.Records) != 1 || len(got.Online.Connections) != 2 || got.Online.Connections[1].ConnectionId != nil {
			t.Fatalf("batch: %+v", got)
		}
	}
}

func TestTelemetryBatchSkipsFailedSource(t *testing.T) {
	lookup := &testBatchAuthLookup{testAuthLookup: testAuthLookup{calls: map[string]int{}}}
	source := &testTelemetrySource{result: NativeTelemetry{
		TrafficError: errors.New("traffic failed"),
		Traffic:      []NativeTrafficRecord{{NativeAuthID: "ignored"}},
		Online:       []NativeOnlineRecord{{NativeAuthID: "unknown", Count: 1}},
	}}
	got := NewTelemetryCollector(source, lookup).Collect(context.Background())
	if got.TrafficError == nil || got.OnlineError != nil || len(got.Online.Connections) != 1 || len(lookup.batches) != 1 || len(lookup.batches[0]) != 1 || lookup.batches[0][0] != "unknown" {
		t.Fatalf("partial failure: %+v %+v", got, lookup)
	}
	source.result = NativeTelemetry{}
	lookup.batches = nil
	NewTelemetryCollector(source, lookup).Collect(context.Background())
	if len(lookup.batches) != 0 {
		t.Fatal("looked up empty batch")
	}
}
