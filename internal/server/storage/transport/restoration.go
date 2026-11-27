package transport

import (
	"encoding/json"
	"strings"
	"time"

	"laz/internal/common/queue"
	"laz/internal/server/agent/operations"
)

func restorationMessage(step string, raw []byte, now time.Time) (queue.Message, error) {
	if strings.HasPrefix(step, "cascade.") {
		var p operations.CascadeUpdate
		if err := json.Unmarshal(raw, &p); err != nil {
			return queue.Message{}, err
		}
		p.DeadlineMS = now.Add(operations.SettingsStepLifetime).UnixMilli()
		target := operations.CascadeRollback
		// Once publication succeeded only credential cleanup may be retried.
		if step == operations.CascadeCleanup {
			target = operations.CascadeCleanup
		}
		return p.Message(target), nil
	}
	var p operations.SettingsUpdate
	if err := json.Unmarshal(raw, &p); err != nil {
		return queue.Message{}, err
	}
	if step == operations.SettingsCascadeCleanup {
		return p.Message(step), nil
	}
	return p.Message(operations.SettingsRollback), nil
}
