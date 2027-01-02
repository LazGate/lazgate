package shoes

import (
	"context"
	pb "laz/generated/nodeproto/agentcommon"
	"sync/atomic"
	"time"

	agentcommon "laz/internal/agent/common"
	"laz/internal/agent/shoes/native"
)

type telemetrySource struct {
	client      *native.Client
	certificate atomic.Pointer[pb.CertificateObservation]
}

func (s *telemetrySource) ReadTelemetry(ctx context.Context, _ time.Time) agentcommon.NativeTelemetry {
	snapshot, err := s.client.Stats(ctx)
	s.certificate.Store(&pb.CertificateObservation{ExpiresAtUnix: snapshot.CertificateExpiresAt, CollectionFailed: err != nil})
	if err != nil {
		return agentcommon.NativeTelemetry{TrafficError: err, OnlineError: err}
	}
	result := agentcommon.NativeTelemetry{InvocationID: snapshot.InstanceID}
	for _, u := range snapshot.Users {
		id := u.ID.String()
		result.Traffic = append(result.Traffic, agentcommon.NativeTrafficRecord{NativeAuthID: id, RXBytes: u.RX, TXBytes: u.TX})
		if u.Connections > 0 {
			result.Online = append(result.Online, agentcommon.NativeOnlineRecord{NativeAuthID: id, Count: int(u.Connections)})
		}
	}
	return result
}
