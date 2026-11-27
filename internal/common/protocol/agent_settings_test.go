package protocol

import (
	"testing"
)

func TestAgentSettingsTypedDecode(t *testing.T) {
	v, err := DecodeAgentSettings([]byte(`{"revision":9,"telemetry":{"retention_days":7,"heartbeat_interval_seconds":40}}`))
	if err != nil || v.Revision != 9 || v.Telemetry.RetentionDays != 7 || v.Telemetry.HeartbeatIntervalSeconds != 40 || v.Telemetry.CollectionIntervalSeconds != 30 {
		t.Fatal(v, err)
	}
	for _, raw := range []string{`null`, `[]`, `{`, `{"telemetry":null}`, `{"revision":0}`, `{"typo":1}`, `{"telemetry":{"retention_days":0}}`, `{"telemetry":{"collection_interval_seconds":1}}`, `{"revision":3} {}`} {
		if _, err := DecodeAgentSettings([]byte(raw)); err == nil {
			t.Fatal("accepted", raw)
		}
	}
}
