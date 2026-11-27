package native

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

func (c *Client) RemovePeer(ctx context.Context, publicKey string) error {
	if strings.TrimSpace(publicKey) == "" {
		return errors.New("public key is required")
	}
	argv := c.execArgv("awg", "set", c.iface, "peer", publicKey, "remove")
	_, err := c.runtime.Run(ctx, argv, nil)
	if err != nil {
		return err
	}
	return nil
}

type PeerOptions struct {
	AllowedIPs          []string
	PersistentKeepalive int
	PresharedKey        string
}

type PeerCommand struct {
	argv    []string
	stdin   []byte
	secrets []string
}

func (c *Client) SetPeer(ctx context.Context, plan PeerCommand) error {
	_, err := c.runtime.Run(ctx, plan.argv, plan.stdin, plan.secrets...)
	if err != nil {
		return err
	}
	return nil
}

func (c *Client) PreparePeer(publicKey string, opts PeerOptions) (PeerCommand, error) {
	if strings.TrimSpace(publicKey) == "" {
		return PeerCommand{}, errors.New("public key is required")
	}
	plan := PeerCommand{argv: c.execArgv("awg", "set", c.iface, "peer", publicKey)}
	if len(opts.AllowedIPs) > 0 {
		allowedIPs, err := validateAllowedCIDRs(opts.AllowedIPs)
		if err != nil {
			return PeerCommand{}, fmt.Errorf("invalid allowed ips: %w", err)
		}
		plan.argv = append(plan.argv, "allowed-ips", strings.Join(allowedIPs, ","))
	}
	if opts.PersistentKeepalive > 0 {
		plan.argv = append(plan.argv, "persistent-keepalive", fmt.Sprintf("%d", opts.PersistentKeepalive))
	}
	if strings.TrimSpace(opts.PresharedKey) != "" {
		dir, err := newPSKTmpfsDir()
		if err != nil {
			return PeerCommand{}, err
		}
		peerArgs := plan.argv[len(c.execArgv("awg", "set", c.iface, "peer", publicKey)):]
		scriptArgs := []string{"sh", "-ceu", pskStdinScript, "sh", c.awgBinary, fmt.Sprint(c.useSudo), c.iface, publicKey, dir}
		scriptArgs = append(scriptArgs, peerArgs...)
		plan.argv = scriptArgs
		plan.stdin = []byte(strings.TrimSpace(opts.PresharedKey) + "\n")
		plan.secrets = append(plan.secrets, opts.PresharedKey)
	}
	return plan, nil
}

func newPSKTmpfsDir() (string, error) {
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return "", fmt.Errorf("generate PSK tmpfs directory ID: %w", err)
	}
	return pskTmpfsPrefix + hex.EncodeToString(id), nil
}
