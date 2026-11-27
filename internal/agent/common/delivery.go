package common

import (
	"context"
	"time"

	"laz/internal/common/queue"
)

type telemetrySchedule interface {
	NextTelemetryRepair(context.Context) (time.Time, error)
}

type telemetryWakeup interface {
	TelemetryWakeup() <-chan struct{}
}

func drainDeliveryWake(ch <-chan struct{}) {
	select {
	case <-ch:
	default:
	}
}

func (p *Processor[C, S]) runDeliveryLoop(ctx context.Context, safety time.Duration) {
	transport, _ := p.transport.(queue.OutboxSchedule)
	source, _ := p.state.(telemetrySchedule)
	var outboxWake, sourceWake <-chan struct{}
	if transport != nil {
		outboxWake = transport.OutboxWakeup()
	}
	if wake, ok := p.state.(telemetryWakeup); ok {
		sourceWake = wake.TelemetryWakeup()
	}
	for ctx.Err() == nil {
		// Drain before reading: commits during the pass must leave a wakeup.
		drainDeliveryWake(p.usageNow)
		drainDeliveryWake(outboxWake)
		drainDeliveryWake(sourceWake)
		delay := safety
		if p.client.IsConnected() {
			workCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			err := p.flushUsage(workCtx)
			if err == nil && transport != nil {
				var next time.Time
				next, err = transport.NextOutboxWake(workCtx, p.cfg.Identity.NodeID, p.usage.expirationPolicy())
				delay = deliveryDelay(delay, next)
			}
			if err == nil && source != nil {
				var next time.Time
				next, err = source.NextTelemetryRepair(workCtx)
				delay = deliveryDelay(delay, next)
			}
			cancel()
			if err != nil && ctx.Err() == nil {
				p.logger.Warn("telemetry delivery failed", "error", err)
				delay = min(safety, time.Second)
			}
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-p.usageNow:
			timer.Stop()
		case <-outboxWake:
			timer.Stop()
		case <-sourceWake:
			timer.Stop()
		case <-timer.C:
		}
	}
}

func deliveryDelay(current time.Duration, next time.Time) time.Duration {
	if next.IsZero() {
		return current
	}
	return min(current, max(0, time.Until(next)))
}
