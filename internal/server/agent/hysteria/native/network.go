package native

import (
	"context"
	"errors"
	"fmt"

	"golang.org/x/crypto/ssh"
)

func (c *Client) CheckUDPPort(ctx context.Context, conn *ssh.Client, port int) error {
	script := fmt.Sprintf(`ss -H -lun | awk '{print $4}' | grep -Eq ':(%d)$' && exit 20 || true`, port)
	if _, err := c.runSSH(ctx, conn, script); err != nil {
		return errors.New("выбранный UDP порт Hysteria2 уже занят")
	}
	return nil
}

func (c *Client) TCPListeners(ctx context.Context, conn *ssh.Client) ([]TCPListener, error) {
	out, err := c.runSSH(ctx, conn, "ss -H -ltn")
	return ParseTCPListeners(out), err
}
