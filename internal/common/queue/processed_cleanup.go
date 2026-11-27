package queue

import (
	"context"
	"sort"
	"time"
)

// ProcessedRetention controls how long a saved outcome can be replayed.
// These durations do not control execution or delivery of outbox messages.
type ProcessedRetention struct {
	Succeeded   time.Duration
	Failed      time.Duration
	Unprocessed time.Duration
}

type ProcessedCleanupPolicy struct {
	Default         ProcessedRetention
	ByType          map[string]ProcessedRetention
	TelemetryMaxTTL time.Duration
}

func DefaultProcessedCleanupPolicy() ProcessedCleanupPolicy {
	defaults := ProcessedRetention{Succeeded: time.Hour, Failed: 24 * time.Hour, Unprocessed: 24 * time.Hour}
	auth := ProcessedRetention{Succeeded: 15 * time.Minute, Failed: time.Hour, Unprocessed: time.Hour}
	traffic := ProcessedRetention{Succeeded: time.Hour, Failed: 7 * 24 * time.Hour, Unprocessed: 7 * 24 * time.Hour}
	response := ProcessedRetention{Succeeded: 48 * time.Hour, Failed: 48 * time.Hour, Unprocessed: 48 * time.Hour}
	return ProcessedCleanupPolicy{Default: defaults, TelemetryMaxTTL: TrafficLifetime, ByType: map[string]ProcessedRetention{
		"auth_refresh":               auth,
		"runtime_command":            defaults,
		"traffic_batch":              traffic,
		"server_config_apply_result": response, "agent_settings_result": response,
		"runtime_command_result": response, "auth_refresh_result": response,
	}}
}

func (s *SQLStore) cleanupProcessed(ctx context.Context, policy ProcessedCleanupPolicy) error {
	const table = "transport_processed_messages"
	nowMS := time.Now().UTC().UnixMilli()
	if policy.TelemetryMaxTTL > 0 {
		if _, err := s.exec(ctx, `delete from transport_processed_messages where status!='processing' and type in ('traffic_batch','vpn_state') and processed_at_ms<=?`, nowMS-policy.TelemetryMaxTTL.Milliseconds()); err != nil {
			return err
		}
	}
	var rules []cleanupRule
	add := func(typ string, p ProcessedRetention) {
		rules = append(rules, cleanupRule{StatusSucceeded, typ, p.Succeeded}, cleanupRule{StatusFailed, typ, p.Failed}, cleanupRule{StatusUnprocessed, typ, p.Unprocessed})
	}
	keys := make([]string, 0, len(policy.ByType))
	for typ := range policy.ByType {
		keys = append(keys, typ)
	}
	sort.Strings(keys)
	for _, typ := range keys {
		add(typ, policy.ByType[typ])
	}
	add("", policy.Default)
	return s.cleanupByRules(ctx, table, "processed_at_ms", nowMS, rules)
}
