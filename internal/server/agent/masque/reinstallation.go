package masque

import (
	"encoding/json"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
)

func ReinstallationSeed(id, initiator util.UUID, seed json.RawMessage) (util.UUID, queue.Message, error) {
	var s installState
	if err := json.Unmarshal(seed, &s); err != nil {
		return util.UUID{}, queue.Message{}, err
	}
	// Do not inherit the source operation's input authority.
	s.InputEdited = false
	s.Input.EnableUFW = false
	s.Replaces = s.InstallationID
	s.InstallationID = util.New()
	s.OperationID = id
	certs, err := provisioning.GenerateMTLSFiles(s.InstallationID)
	if err != nil {
		return util.UUID{}, queue.Message{}, err
	}
	s.MTLS = certs
	next, err := operations.ReinstallationBootstrap(id, "masque", s, provisioning.SSHConfig{Host: s.Input.SSHHost, Port: s.Input.SSHPort, User: "lazgate-masque-agent", PrivateKey: s.SSHKey})
	return s.InstallationID, next, err
}
