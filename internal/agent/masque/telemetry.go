package masque

import (
	"context"
	"time"

	agentcommon "laz/internal/agent/common"
	"laz/internal/agent/masque/native"
)

type telemetrySource struct{ client *native.Client }

func (s telemetrySource) ReadTelemetry(ctx context.Context, _ time.Time) agentcommon.NativeTelemetry {
	snapshot, err := s.client.CollectStats(ctx)
	if err != nil {
		return agentcommon.NativeTelemetry{TrafficError: err, OnlineError: err}
	}
	result := agentcommon.NativeTelemetry{InvocationID: snapshot.InstanceID}
	for _, r := range snapshot.Traffic {
		result.Traffic = append(result.Traffic, agentcommon.NativeTrafficRecord{NativeAuthID: r.ID.String(), RXBytes: int64(r.RX), TXBytes: int64(r.TX)})
	}
	for _, id := range snapshot.Online {
		result.Online = append(result.Online, agentcommon.NativeOnlineRecord{NativeAuthID: id.String(), Count: 1})
	}
	return result
}

type runtimeCollector struct{ client *native.Client }

func (c runtimeCollector) Collect(ctx context.Context) (agentcommon.CollectionResult[agentcommon.RuntimeSnapshot], error) {
	status, err := c.client.Status(ctx)
	return agentcommon.CollectionResult[agentcommon.RuntimeSnapshot]{Value: agentcommon.RuntimeSnapshot{Status: status}}, err
}
