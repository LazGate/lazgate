package provisioning

import (
	"encoding/json"
	"errors"
	"gopkg.in/yaml.v3"
	cp "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
)

// PrepareAgentSettings is shared by SSH installers and the local bootstrap.
// The persisted snapshot also marks installations that must receive later changes.
func PrepareAgentSettings(source any, id util.UUID) (*cp.AgentSettings, error) {
	st, ok := source.(interface {
		PrepareAgentSettings(util.UUID) (*cp.AgentSettings, error)
	})
	if !ok {
		return nil, errors.New("agent settings provisioning store unavailable")
	}
	v, err := st.PrepareAgentSettings(id)
	if err != nil {
		return nil, err
	}
	return v, protocol.ValidateAgentSettings(v)
}
func WithAgentSettings(config string, v *cp.AgentSettings) (string, error) {
	if err := protocol.ValidateAgentSettings(v); err != nil {
		return "", err
	}
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(config), &doc); err != nil {
		return "", err
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	var settings map[string]any
	if err = yaml.Unmarshal(raw, &settings); err != nil {
		return "", err
	}
	doc["agent_settings"] = settings
	out, err := yaml.Marshal(doc)
	return string(out), err
}
