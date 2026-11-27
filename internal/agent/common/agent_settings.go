package common

import (
	"context"
	"errors"
	"google.golang.org/protobuf/proto"
	cp "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/protocol"
	"time"
)

const (
	heartbeatCheckTimeout      = 5 * time.Second
	telemetryCollectionTimeout = 20 * time.Second
)

type agentSettingsStore interface {
	LoadAgentSettings(context.Context) (*cp.AgentSettings, error)
	SaveAgentSettings(context.Context, *cp.AgentSettings) error
}
type agentSettingsApplier interface {
	ApplyAgentSettings(context.Context, *cp.AgentSettings) error
}

func (p *Processor[C, S]) ApplyAgentSettings(ctx context.Context, v *cp.AgentSettings) error {
	if p.maintenance.Load() { return ErrMaintenance }
	if err := protocol.ValidateAgentSettings(v); err != nil {
		return err
	}
	p.settingsMu.Lock()
	defer p.settingsMu.Unlock()
	st, ok := p.state.(agentSettingsStore)
	if !ok {
		return errors.New("agent settings storage unavailable")
	}
	// Revision checks use durable settings. Queue cutoffs are computed at read time.
	old, err := st.LoadAgentSettings(ctx)
	if err != nil {
		return errors.New("cannot read saved agent settings")
	}
	if old != nil {
		if v.Revision < old.Revision {
			return errors.New("stale agent settings revision")
		}
		if v.Revision == old.Revision && !proto.Equal(v, old) {
			return errors.New("conflicting agent settings revision")
		}
	}
	v = proto.Clone(v).(*cp.AgentSettings)
	if err := st.SaveAgentSettings(ctx, v); err != nil {
		return errors.New("cannot save agent settings")
	}
	p.publishSettings(v)
	return nil
}
func (p *Processor[C, S]) publishSettings(v *cp.AgentSettings) {
	old := p.settings.Swap(v)
	if !proto.Equal(old, v) {
		requestSignal(p.telemetryChanged)
		requestSignal(p.heartbeatChanged)
		requestSignal(p.usageNow)
	}
}
func (p *Processor[C, S]) initializeSettings(ctx context.Context) error {
	st, ok := p.state.(agentSettingsStore)
	if !ok {
		return nil
	}
	v, err := st.LoadAgentSettings(ctx)
	if err != nil {
		return err
	}
	if v == nil {
		v = p.cfg.AgentSettings
		if v == nil {
			return errors.New("bootstrap agent_settings are required for a new installation")
		}
	}
	return p.ApplyAgentSettings(ctx, v)
}

// Only local database work is serialized. Network delivery never holds settingsMu.
// Reload durable settings after a restart before repairing source reports.
func (p *Processor[C, S]) prepareOutbox(ctx context.Context) error {
	p.settingsMu.Lock()
	defer p.settingsMu.Unlock()
	if st, ok := p.state.(agentSettingsStore); ok {
		v, err := st.LoadAgentSettings(ctx)
		if err != nil {
			return err
		}
		if v != nil && !proto.Equal(v, p.settings.Load()) {
			p.publishSettings(v)
		}
	}
	return p.usage.EnsureOutbox(ctx)
}
func (p *Processor[C, S]) telemetryInterval() time.Duration {
	if v := p.settings.Load(); v != nil {
		return time.Duration(v.Telemetry.CollectionIntervalSeconds) * time.Second
	}
	return p.cfg.TelemetryInterval
}
func (p *Processor[C, S]) heartbeatInterval() time.Duration {
	if v := p.settings.Load(); v != nil {
		return time.Duration(v.Telemetry.HeartbeatIntervalSeconds) * time.Second
	}
	return p.cfg.HeartbeatInterval
}
