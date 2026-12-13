package store

import (
	"context"
	"laz/internal/server/common/model"
	"testing"
	"time"
)

func TestAgentSettingsDefaultsAndRevision(t *testing.T) {
	s := openTargetSQLite(t)
	first, err := s.GetAgentSettings()
	if err != nil || first.Telemetry.RetentionDays != 14 || first.Telemetry.CollectionIntervalSeconds != 30 || first.Telemetry.HeartbeatIntervalSeconds != 20 {
		t.Fatal(first, err)
	}
	// Existing installation with no telemetry fields gets the same defaults.
	if _, err = s.exec(`insert into application_settings(id,payload) values(1,'{"name":"Existing"}')`); err != nil {
		t.Fatal(err)
	}
	value, err := s.GetApplicationSettings()
	if err != nil || value.TelemetryRetentionDays != 14 || value.AvailabilityRetentionDays != 30 || value.TrafficRetentionDays != 30 {
		t.Fatal(value, err)
	}
	value.HeartbeatIntervalSeconds = 300
	if err = s.SaveApplicationSettings(value); err != nil {
		t.Fatal(err)
	}
	next, err := s.GetAgentSettings()
	if err != nil || next.Revision <= first.Revision || next.Telemetry.HeartbeatIntervalSeconds != 300 {
		t.Fatal(next, err)
	}
}

func TestHeartbeatTransitionUsesPreviousInterval(t *testing.T) {
	s := openTargetSQLite(t)
	n := mustCreateNode(t, s, model.NodeTypeNativeHy2, "policy-transition")
	instance, err := s.CreateNodeInstance(model.NodeInstance{NodeID: n.ID, Host: "192.0.2.62"})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := s.CreateAgentInstallation(model.AgentInstallation{NodeInstanceID: instance.ID, AgentType: "hysteria2", CertificateFingerprintSHA256: testHash("policy-transition")})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	rt := model.NodeRuntime{AgentInstallationID: agent.ID, NodeInstanceID: instance.ID, AgentStatus: "online", HeartbeatIntervalSeconds: 300, LastHeartbeatAt: now, UpdatedAt: now}
	if err = s.UpsertNodeRuntime(rt); err != nil {
		t.Fatal(err)
	}
	rt.HeartbeatIntervalSeconds = 5
	rt.LastHeartbeatAt = now.Add(300 * time.Second)
	rt.UpdatedAt = rt.LastHeartbeatAt
	if err = s.UpsertNodeRuntime(rt); err != nil {
		t.Fatal(err)
	}
	var gaps int
	if err = s.queryRow("select count(*) from node_status_intervals where status='offline'").Scan(&gaps); err != nil || gaps != 0 {
		t.Fatal("false offline during transition", gaps, err)
	}
	saved, err := s.GetNodeRuntime(agent.ID)
	if err != nil || saved.HeartbeatFreshness() != 15*time.Second {
		t.Fatal(saved, err)
	}
}

func TestConfiguredRetentionBoundaries(t *testing.T) {
	s := openTargetSQLite(t)
	if err := s.InitializeTelemetry("UTC"); err != nil {
		t.Fatal(err)
	}
	policy := (model.ApplicationSettings{Name: "LazGate"}).WithTelemetryDefaults()
	policy.TelemetryRetentionDays = 2
	policy.TrafficRetentionDays = 3
	policy.AvailabilityRetentionDays = 4
	if err := s.SaveApplicationSettings(policy); err != nil {
		t.Fatal(err)
	}
	user := mustCreateUser(t, s, "retention-policy")
	node := mustCreateNode(t, s, model.NodeTypeNativeHy2, "retention-policy")
	instance, err := s.CreateNodeInstance(model.NodeInstance{NodeID: node.ID, Host: "192.0.2.63"})
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := s.CreateConnectionBundle(testHysteriaBundle(user.ID, node.ID, "retention-policy"))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().Truncate(time.Millisecond)
	rawCutoff := at.Add(-48 * time.Hour).UnixMilli()
	for _, v := range []struct {
		name       string
		received   int64
		aggregated bool
	}{{"old", rawCutoff - 1, true}, {"boundary", rawCutoff, true}, {"pending", rawCutoff - 1, false}} {
		if _, err = s.exec(`insert into usage_records(request_id,connection_id,node_instance_id,from_ms,to_ms,received_at_ms,rx_bytes,tx_bytes,aggregated) values(?,?,?,?,?,?,1,1,?)`, testUUID(v.name), bundle.Connection.ID, instance.ID, rawCutoff-1000, rawCutoff-999, v.received, v.aggregated); err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range trafficTables {
		cutoff := at.Add(-72 * time.Hour).UnixMilli()
		for i, v := range []struct {
			end        int64
			aggregated bool
		}{{cutoff, true}, {cutoff + 1, true}, {cutoff - 1, false}} {
			query := "insert into " + table + "(user_id,node_instance_id,bucket_start_ms,bucket_end_ms,rx_bytes,tx_bytes,connections_json) values(?,?,?,?,1,1,'[]')"
			args := []any{user.ID, instance.ID, int64(i), v.end}
			if table != "traffic_monthly" {
				query = "insert into " + table + "(user_id,node_instance_id,bucket_start_ms,bucket_end_ms,rx_bytes,tx_bytes,connections_json,aggregated) values(?,?,?,?,1,1,'[]',?)"
				args = append(args, v.aggregated)
			}
			if _, err = s.exec(query, args...); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err = s.CleanupTelemetryBatch(context.Background(), at); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = s.queryRow("select count(*) from usage_records").Scan(&count); err != nil || count != 2 {
		t.Fatal("raw boundary or pending deleted", count, err)
	}
	for _, table := range trafficTables {
		want := 2
		if table == "traffic_monthly" {
			want = 3
		}
		if err = s.queryRow("select count(*) from " + table).Scan(&count); err != nil || count != want {
			t.Fatal(table, count, err)
		}
	}
	policy.TelemetryRetentionDays = 1
	if err = s.SaveApplicationSettings(policy); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CleanupTelemetryBatch(context.Background(), at); err != nil {
		t.Fatal(err)
	}
	if err = s.queryRow("select count(*) from usage_records").Scan(&count); err != nil || count != 1 {
		t.Fatal("new policy not applied", count, err)
	}
}

func TestAgentSettingsBaselineUsesAcknowledgedPayload(t *testing.T) {
	s := openTargetSQLite(t)
	n := mustCreateNode(t, s, model.NodeTypeNativeHy2, "journal-baseline")
	instance, err := s.CreateNodeInstance(model.NodeInstance{NodeID: n.ID, Host: "192.0.2.63"})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := s.CreateAgentInstallation(model.AgentInstallation{NodeInstanceID: instance.ID, AgentType: "hysteria2", CertificateFingerprintSHA256: testHash("journal-baseline")})
	if err != nil {
		t.Fatal(err)
	}
	initial, err := s.PrepareAgentSettings(agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	cfg := (model.ApplicationSettings{}).WithTelemetryDefaults()
	for i := 0; i < 2; i++ {
		cfg.HeartbeatIntervalSeconds = 100 + i
		if err = s.SaveApplicationSettings(cfg); err != nil {
			t.Fatal(err)
		}
		pending, err := s.PendingAgentSettings()
		if err != nil || len(pending) != 1 || pending[0].Previous.GetRevision() != initial.Revision || pending[0].Previous.GetTelemetry().GetHeartbeatIntervalSeconds() != initial.Telemetry.HeartbeatIntervalSeconds {
			t.Fatal("incorrect baseline", pending, err)
		}
		if err = s.MarkAgentSettingsApplied(agent.ID, pending[0].Settings); err != nil {
			t.Fatal(err)
		}
		if err = s.MarkAgentSettingsApplied(agent.ID, initial); err != nil {
			t.Fatal(err)
		}
		initial = pending[0].Settings
	}
}
