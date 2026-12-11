package hysteria

import (
	"encoding/json"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
)

func ReinstallationSeed(id, initiator util.UUID, seed json.RawMessage) (util.UUID, queue.Message, error) {
	var s InstallState
	if err := json.Unmarshal(seed, &s); err != nil {
		return util.UUID{}, queue.Message{}, err
	}
	// Do not inherit the source operation's input authority.
	s.InputEdited = false
	s.Input.EnableUFW = false
	s.Replaces = s.InstallationID
	s.InstallationID = util.New()
	s.EventPrincipal = initiator
	certs, err := provisioning.GenerateMTLSFiles(s.InstallationID)
	if err != nil {
		return util.UUID{}, queue.Message{}, err
	}
	s.CAPEM, s.NodeCertPEM, s.NodeKeyPEM = certs.CAPEM, certs.NodeCertPEM, certs.NodeKeyPEM
	s.Steps = InitialSteps()
	s.Logs = nil
	s.OutgoingIPv6Enabled = nil
	next, err := operations.ReinstallationBootstrap(id, "hysteria", s, provisioning.SSHConfig{Host: s.Input.SSHHost, Port: s.Input.SSHPort, User: "lazgate-hysteria-agent", PrivateKey: s.PrivateKey})
	return s.InstallationID, next, err
}
