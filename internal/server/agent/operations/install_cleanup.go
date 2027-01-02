package operations

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
)

// InstallationCleanupTarget is private orchestration data, never an API response.
// Protocol adapters recover it from the encrypted installation checkpoint.
type InstallationCleanupTarget struct {
	Node           model.Node
	Instance       model.NodeInstance
	InstallationID util.UUID
	Password       string
}

type InstallationCleanupBuilder func(string, queue.Message) (util.UUID, queue.Message, error)
type InstallationCleanupControl interface {
	StartInstallationCleanup(context.Context, util.UUID, util.UUID, util.UUID, InstallationCleanupBuilder) error
}

// InstallationCleanupSeed unwraps the existing bootstrap/system stages without
// executing them. Protocol-specific state decoding remains in its adapter.
func InstallationCleanupSeed(m queue.Message, kind string) (json.RawMessage, *provisioning.SSHConfig, error) {
	prefix := map[string]string{"hysteria2.install": "hysteria", "amneziawg.install": "awg", "shoes.install": "shoes", "masque.install": "masque"}[kind]
	if prefix == "" {
		return nil, nil, errors.New("unsupported installation")
	}
	if IsInstallPreparation(m.Type) {
		var state InstallSystemState
		if err := json.Unmarshal(m.Payload, &state); err != nil {
			return nil, nil, errors.New("invalid saved system preparation")
		}
		// One system wrapper is expected; never recurse through untrusted payloads.
		m = state.Next
	}
	if !strings.HasPrefix(m.Type, prefix+".install.") {
		return nil, nil, errors.New("installation checkpoint protocol mismatch")
	}
	if strings.HasSuffix(m.Type, ".bootstrap") {
		var job BootstrapJob
		if err := json.Unmarshal(m.Payload, &job); err != nil {
			return nil, nil, errors.New("invalid saved bootstrap")
		}
		job.Access.Trust = nil
		return job.Seed, &job.Access, nil
	}
	if prefix == "shoes" || prefix == "masque" {
		return m.Payload, nil, nil
	}
	var envelope struct {
		State json.RawMessage `json:"state"`
	}
	if err := json.Unmarshal(m.Payload, &envelope); err != nil || len(envelope.State) == 0 {
		return nil, nil, errors.New("invalid saved installation state")
	}
	return envelope.State, nil, nil
}
