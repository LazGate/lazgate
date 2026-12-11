package amnezia

import (
	"encoding/json"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"time"
)

func ReinstallationSeed(id, initiator util.UUID, seed json.RawMessage) (util.UUID, queue.Message, error) {
	var s AWGState
	if err := json.Unmarshal(seed, &s); err != nil {
		return util.UUID{}, queue.Message{}, err
	}
	// Do not inherit the source operation's input authority.
	s.InputEdited = false
	s.Input.EnableUFW = false
	s.Replaces = s.Identity.InstallationID
	s.Identity.InstallationID = util.New()
	s.EventPrincipal = initiator
	certs, err := provisioning.GenerateMTLSFiles(s.Identity.InstallationID)
	if err != nil {
		return util.UUID{}, queue.Message{}, err
	}
	s.Identity.CAPEM, s.Identity.NodeCertPEM, s.Identity.NodeKeyPEM = certs.CAPEM, certs.NodeCertPEM, certs.NodeKeyPEM
	s.Runs = 0
	s.BootID = ""
	s.Deadline = time.Now().Add(operations.AWGOperationLifetime)
	s.OutgoingIPv6Enabled = nil
	s.InitialConfiguration = s.Config.ServerPrivateKey != ""
	next, err := operations.ReinstallationBootstrap(id, "awg", s, provisioning.SSHConfig{Host: s.Input.SSHHost, Port: s.Input.SSHPort, User: "lazgate-amnezia-agent", PrivateKey: s.Identity.PrivateKey})
	return s.Identity.InstallationID, next, err
}
