package provisioning

import (
	"encoding/json"
	"errors"
	"laz/internal/common/util"
)

type CleanupCheckpoint struct {
	ID       util.UUID `json:"id"`
	Name     string    `json:"name"`
	Started  int64     `json:"started"`
	Finished int64     `json:"finished"`
}

func parseCleanupStage(installation util.UUID, raw string, completed bool) (*Action, error) {
	var record CleanupCheckpoint
	if err := json.Unmarshal([]byte(raw), &record); err != nil {
		return nil, err
	}
	return record.action(installation, completed)
}

func (record CleanupCheckpoint) action(installation util.UUID, completed bool) (*Action, error) {
	if record.ID.IsZero() || cleanupPurposes[record.Name] == "" || record.Started <= 0 || record.Started > 253402300799999 || record.Finished > 253402300799999 || (completed && record.Finished < record.Started) || (!completed && record.Finished != 0) {
		return nil, errors.New("invalid cleanup stage checkpoint")
	}
	id := installation.Derive("cleanup/" + record.Name + "/" + record.ID.String())
	state := "running"
	if completed {
		state = "done"
	}
	return &Action{Kind: "cleanup_stage", ID: id, Step: "cleanup." + record.Name + "." + id.String(), Name: record.Name, Executor: "root", State: state, StartedAtMS: record.Started, FinishedAtMS: record.Finished}, nil
}

type CleanupResult struct {
	Operation    util.UUID           `json:"operation"`
	Installation util.UUID           `json:"installation"`
	StartedAtMS  int64               `json:"started_at_ms"`
	Checkpoints  []CleanupCheckpoint `json:"checkpoints"`
}

// Only the three completed host stages can be imported from a receipt.
func (result CleanupResult) StageActions() ([]Action, error) {
	if len(result.Checkpoints) != 3 {
		return nil, errors.New("expected resources, shared and account cleanup checkpoints")
	}
	seen := map[string]bool{}
	ids := map[util.UUID]bool{}
	var rows []Action
	for _, cp := range result.Checkpoints {
		if (cp.Name != "resources" && cp.Name != "shared" && cp.Name != "account") || seen[cp.Name] || ids[cp.ID] {
			return nil, errors.New("unexpected cleanup checkpoint")
		}
		seen[cp.Name] = true
		ids[cp.ID] = true
		row, err := cp.action(result.Installation, true)
		if err != nil {
			return nil, err
		}
		rows = append(rows, *row)
	}
	return rows, nil
}
