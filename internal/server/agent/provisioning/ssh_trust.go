package provisioning

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// SSHHostKey is a canonical authorized-key representation of a server public key.
type SSHHostKey string

var ErrSSHTrust = errors.New("SSH host key is not trusted or has changed; confirm the server key before continuing")

type SSHTrustStore interface {
	GetSSHHostKey(host string, port int) (SSHHostKey, error)
}

func ParseSSHHostKey(raw string) (SSHHostKey, error) {
	key, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(raw))
	if err != nil || len(options) != 0 || len(strings.TrimSpace(string(rest))) != 0 {
		return "", errors.New("invalid SSH host public key")
	}
	return SSHHostKey(strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))), nil
}

func (key SSHHostKey) Fingerprint() string {
	parsed, _, _, _, err := ssh.ParseAuthorizedKey([]byte(key))
	if err != nil {
		return ""
	}
	return ssh.FingerprintSHA256(parsed)
}

func SSHEndpoint(host string, port int) (string, int, error) {
	ip, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil || ip.Zone() != "" {
		return "", 0, errors.New("SSH host must be an IP address")
	}
	if port == 0 {
		port = 22
	}
	if port < 1 || port > 65535 {
		return "", 0, errors.New("invalid SSH port")
	}
	return ip.Unmap().String(), port, nil
}

// ProbeSSHHostKey aborts at host-key verification, before any authentication.
func ProbeSSHHostKey(ctx context.Context, host string, port int) (SSHHostKey, error) {
	host, port, err := SSHEndpoint(host, port)
	if err != nil {
		return "", err
	}
	var key SSHHostKey
	stop := errors.New("host key captured")
	_, err = connectSSH(ctx, net.JoinHostPort(host, strconv.Itoa(port)), &ssh.ClientConfig{
		User: "lazgate-key-probe",
		HostKeyCallback: func(_ string, _ net.Addr, public ssh.PublicKey) error {
			key = SSHHostKey(strings.TrimSpace(string(ssh.MarshalAuthorizedKey(public))))
			return stop
		},
	})
	if errors.Is(err, stop) {
		return key, nil
	}
	return "", err
}

func connectSSH(ctx context.Context, address string, config *ssh.ClientConfig) (*ssh.Client, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	closed := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { _ = conn.Close(); close(closed) })
	clientConn, channels, requests, err := ssh.NewClientConn(conn, address, config)
	if !stop() {
		<-closed
	}
	if ctx.Err() != nil {
		_ = conn.Close()
		return nil, ctx.Err()
	}
	if err != nil {
		_ = conn.Close()
		var timeout net.Error
		if errors.As(err, &timeout) && timeout.Timeout() && !time.Now().Before(deadline) {
			return nil, context.DeadlineExceeded
		}
		return nil, err
	}
	if err = conn.SetDeadline(time.Time{}); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return ssh.NewClient(clientConn, channels, requests), nil
}

func sshHostVerifier(ctx context.Context, cfg SSHConfig) (ssh.HostKeyCallback, error) {
	if cfg.Trust == nil {
		return nil, ErrSSHTrust
	}
	host, port, err := SSHEndpoint(cfg.Host, cfg.Port)
	if err != nil {
		return nil, err
	}
	expected, err := cfg.Trust.GetSSHHostKey(host, port)
	if err != nil {
		return nil, fmt.Errorf("load SSH trust: %w", err)
	}
	if expected == "" {
		return nil, ErrSSHTrust
	}
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		actual := SSHHostKey(strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))))
		if actual != expected {
			return fmt.Errorf("%w (%s, expected %s, received %s)", ErrSSHTrust, net.JoinHostPort(host, strconv.Itoa(port)), expected.Fingerprint(), actual.Fingerprint())
		}
		return nil
	}, nil
}
