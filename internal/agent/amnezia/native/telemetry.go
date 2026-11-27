package native

import (
	"context"
	"time"
)

type InterfaceState struct {
	PrivateKey string
	PublicKey  string
	ListenPort uint16
	FwMark     string
	Peers      []PeerState
}

type PeerState struct {
	PublicKey                string
	PresharedKey             string
	Endpoint                 string
	AllowedIPs               []string
	LatestHandshake          time.Time
	LatestHandshakeUnix      int64
	ReceiveBytes             uint64
	TransmitBytes            uint64
	PersistentKeepalive      int
	PersistentKeepaliveRange string
}

func (c *Client) ShowDump(ctx context.Context) (InterfaceState, error) {
	res, err := c.runtime.RunSecretOutput(ctx, c.execArgv("awg", "show", c.iface, "dump"))
	if err != nil {
		return InterfaceState{}, err
	}
	return ParseShowDump(res.Stdout)
}
