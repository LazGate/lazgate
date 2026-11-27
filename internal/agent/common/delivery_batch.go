package common

import (
	"context"
	"errors"
	"time"

	"laz/internal/common/queue"
)

func (p *Processor[C, S]) deliverBatch(ctx context.Context, messages []queue.Message) error {
	sendCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	acks := make(chan telemetryACK, len(messages))
	saved := make(chan error, 1)
	go func() {
		err := persistTelemetryACKs(ctx, acks, time.Second, p.usage.AckBatch)
		if err != nil {
			cancel()
		}
		saved <- err
	}()
	var sendErr error
	for i, message := range messages {
		ack, err := p.sendTelemetry(sendCtx, message)
		if err != nil {
			sendErr = err
			// Release unattempted leases too; previously acknowledged items are
			// owned by the ACK writer and must not be marked failed here.
			for _, pending := range messages[i:] {
				p.usage.Fail(ctx, pending.ID, err)
			}
			break
		}
		acks <- telemetryACK{id: message.ID, ack: ack}
	}
	close(acks)
	return errors.Join(sendErr, <-saved)
}

// The writer is independent of network waits: an ACK is persisted within the
// flush interval even when the next request stalls. No transaction spans I/O.
func persistTelemetryACKs(ctx context.Context, input <-chan telemetryACK, interval time.Duration, save func(context.Context, []telemetryACK) error) error {
	var pending []telemetryACK
	var deadline <-chan time.Time
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	flush := func() error {
		if len(pending) == 0 {
			return nil
		}
		if err := save(ctx, pending); err != nil {
			return err
		}
		pending = nil
		timer.Stop()
		deadline = nil
		return nil
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case ack, ok := <-input:
			if !ok {
				return flush()
			}
			if len(pending) == 0 {
				timer.Reset(interval)
				deadline = timer.C
			}
			pending = append(pending, ack)
			if len(pending) >= 10 {
				if err := flush(); err != nil {
					return err
				}
			}
		case <-deadline:
			if err := flush(); err != nil {
				return err
			}
		}
	}
}
