package common

import (
	"context"
	"encoding/hex"
	"errors"
	"time"

	commonproto "laz/generated/nodeproto/agentcommon"
	agentstore "laz/internal/agent/store"
	protocol "laz/internal/common/protocol"
	"laz/internal/common/util"
)

type NativeTrafficRecord struct {
	NativeAuthID     string
	RXBytes, TXBytes int64
}
type NativeOnlineRecord struct {
	NativeAuthID string
	Count        int
}
type NativeTelemetry struct {
	// InvocationID is optional when the native API supplies an atomic counter epoch.
	InvocationID util.UUID
	Traffic      []NativeTrafficRecord
	Online       []NativeOnlineRecord
	TrafficError error
	OnlineError  error
}
type TelemetrySource interface {
	ReadTelemetry(context.Context, time.Time) NativeTelemetry
}
type TelemetrySnapshot struct {
	Traffic      agentstore.TrafficSnapshot
	Online       *commonproto.OnlineReport
	TrafficError error
	OnlineError  error
}
type TelemetryCollector struct {
	source TelemetrySource
	lookup AuthLookup
}

// BatchAuthLookup is optional; adapters implementing only AuthLookup still work.
type BatchAuthLookup interface {
	GetConnectionIDsByNativeAuthIDs(context.Context, []string) (map[string]util.UUID, error)
}

func NewTelemetryCollector(source TelemetrySource, lookup AuthLookup) *TelemetryCollector {
	return &TelemetryCollector{source: source, lookup: lookup}
}
func (c *TelemetryCollector) Collect(ctx context.Context) TelemetrySnapshot {
	now := time.Now().UTC()
	native := c.source.ReadTelemetry(ctx, now)
	result := TelemetrySnapshot{Traffic: agentstore.TrafficSnapshot{CollectedMS: now.UnixMilli()}, TrafficError: native.TrafficError, OnlineError: native.OnlineError}
	if !native.InvocationID.IsZero() {
		result.Traffic.InvocationID = hex.EncodeToString(native.InvocationID[:])
	}
	ids := map[string]util.UUID{}
	failures := map[string]error{}
	if lookup, ok := c.lookup.(BatchAuthLookup); ok {
		var requested []string
		seen := map[string]bool{}
		add := func(id string) {
			if !seen[id] {
				seen[id] = true
				requested = append(requested, id)
			}
		}
		if result.TrafficError == nil {
			for _, r := range native.Traffic {
				add(r.NativeAuthID)
			}
		}
		if result.OnlineError == nil {
			for _, r := range native.Online {
				if r.NativeAuthID != "" && r.Count > 0 {
					add(r.NativeAuthID)
				}
			}
		}
		if len(requested) > 0 {
			resolved, err := lookup.GetConnectionIDsByNativeAuthIDs(ctx, requested)
			for _, id := range requested {
				ids[id] = resolved[id]
				failures[id] = err
			}
		}
	}
	resolve := func(id string) (util.UUID, error) {
		if v, ok := ids[id]; ok {
			return v, failures[id]
		}
		v, err := c.lookup.GetConnectionIDByNativeAuthID(ctx, id)
		if errors.Is(err, agentstore.ErrNotFound) {
			err = nil
			v = util.UUID{}
		}
		ids[id] = v
		failures[id] = err
		return v, err
	}
	if result.TrafficError == nil {
		for _, r := range native.Traffic {
			id, err := resolve(r.NativeAuthID)
			if err != nil {
				result.TrafficError = err
				break
			}
			if !id.IsZero() {
				result.Traffic.Records = append(result.Traffic.Records, agentstore.UsageRecord{ConnectionID: id, RXBytes: r.RXBytes, TXBytes: r.TXBytes})
			}
		}
	}
	if result.OnlineError == nil {
		result.Online = &commonproto.OnlineReport{AtMs: now.UnixMilli()}
		for _, r := range native.Online {
			if r.NativeAuthID == "" || r.Count <= 0 {
				continue
			}
			id, err := resolve(r.NativeAuthID)
			if err != nil {
				result.OnlineError = err
				result.Online = nil
				break
			}
			result.Online.Connections = append(result.Online.Connections, &commonproto.OnlineConnection{ConnectionId: protocol.ToProtoUUID(id), NativeAuthId: r.NativeAuthID, Count: int32(r.Count)})
		}
	}
	return result
}
