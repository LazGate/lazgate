package common

import (
	"context"
	cp "laz/generated/nodeproto/agentcommon"
	hy "laz/generated/nodeproto/hysteria"
	st "laz/internal/agent/store"
	"laz/internal/common/queue"
	"testing"
	"testing/synctest"
	"time"
)

type timerSettingsState struct{ processorTestState }

func (timerSettingsState) LoadAgentSettings(context.Context) (*cp.AgentSettings, error) {
	return nil, nil
}
func (timerSettingsState) SaveAgentSettings(context.Context, *cp.AgentSettings) error {
	return nil
}

type timerSettingsOutbox struct{ queue.NopStore }

func TestTelemetryTimersRearmAndStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := &processorTestClient{heartbeats: make(chan *cp.Heartbeat, 10)}
		state := timerSettingsState{processorTestState{snapshots: make(chan st.TrafficSnapshot, 10)}}
		p := NewProcessor[*hy.EditServerConfig, *hy.ServerMessage](ProcessorConfig{TelemetryInterval: time.Hour, HeartbeatInterval: time.Hour, ReadInvocation: func(context.Context, string) (string, error) { return "11111111111141118111111111111111", nil }}, client, &processorTestDelegate{}, state, timerSettingsOutbox{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go p.telemetryLoop(ctx)
		go p.heartbeatLoop(ctx)
		synctest.Wait()
		<-client.heartbeats
		<-state.snapshots
		if err := p.ApplyAgentSettings(ctx, &cp.AgentSettings{Revision: 1, Telemetry: &cp.AgentTelemetrySettings{RetentionDays: 14, CollectionIntervalSeconds: 5, HeartbeatIntervalSeconds: 5}}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if h := <-client.heartbeats; h.HeartbeatIntervalSeconds != 5 {
			t.Fatal(h)
		}
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if len(client.heartbeats) != 1 || len(state.snapshots) != 1 {
			t.Fatal("timers remained on old interval")
		}
		<-client.heartbeats
		<-state.snapshots
		if err := p.ApplyAgentSettings(ctx, &cp.AgentSettings{Revision: 2, Telemetry: &cp.AgentTelemetrySettings{RetentionDays: 14, CollectionIntervalSeconds: 3600, HeartbeatIntervalSeconds: 3600}}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		<-client.heartbeats
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if len(client.heartbeats) != 0 || len(state.snapshots) != 0 {
			t.Fatal("old timer remained active")
		}
		cancel()
		synctest.Wait()
	})
}
