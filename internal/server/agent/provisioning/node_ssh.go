package provisioning

import (
	"context"
	"encoding/base64"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

type NodeSSHStore interface {
	SSHTrustStore
	GetActiveNodeInstance(util.UUID) (model.NodeInstance, error)
}

// RunNodeScript uses the installation's stored, trusted SSH identity.
func RunNodeScript(ctx context.Context, st NodeSSHStore, id util.UUID, script string) (string, error) {
	i, err := st.GetActiveNodeInstance(id)
	if err != nil {
		return "", err
	}
	c, err := DialSSH(ctx, SSHConfig{Trust: st, Host: i.Host, Port: i.SSHPort, User: i.SSHUser, PrivateKey: i.SSHKey})
	if err != nil {
		return "", err
	}
	defer c.Close()
	return RunSSH(ctx, c, "printf '%s' '"+base64.StdEncoding.EncodeToString([]byte(script))+"' | base64 -d | sudo -n sh -s")
}
