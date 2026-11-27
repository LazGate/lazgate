package common

import (
	"encoding/json"
	"gopkg.in/yaml.v3"
	cp "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/protocol"
)

// BootstrapSettings is only a seed; the database wins on every later start.
type BootstrapSettings struct{ Value *cp.AgentSettings }

func (s *BootstrapSettings) UnmarshalYAML(n *yaml.Node) error {
	var v map[string]any
	if err := n.Decode(&v); err != nil {
		return err
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	s.Value, err = protocol.DecodeAgentSettings(raw)
	return err
}
