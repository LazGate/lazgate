package provisioning

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

type testTrust SSHHostKey

func (v testTrust) GetSSHHostKey(string, int) (SSHHostKey, error) { return SSHHostKey(v), nil }

func sshTestServer(t *testing.T, onChannels func(<-chan ssh.NewChannel)) (SSHConfig, *atomic.Int32) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ParseSSHHostKey(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
	if err != nil {
		t.Fatal(err)
	}
	var attempts atomic.Int32
	config := &ssh.ServerConfig{PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) { attempts.Add(1); return nil, nil }}
	config.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				server, channels, requests, err := ssh.NewServerConn(conn, config)
				if err != nil {
					return
				}
				defer server.Close()
				go ssh.DiscardRequests(requests)
				if onChannels != nil {
					onChannels(channels)
				} else {
					for ch := range channels {
						ch.Reject(ssh.UnknownChannelType, "test")
					}
				}
			}()
		}
	}()
	host, rawPort, _ := net.SplitHostPort(listener.Addr().String())
	port, _ := strconv.Atoi(rawPort)
	return SSHConfig{Host: host, Port: port, User: "test", Password: "test-only", Trust: testTrust(key)}, &attempts
}

func TestSSHTrustBeforeAuthentication(t *testing.T) {
	cfg, attempts := sshTestServer(t, nil)
	key, err := ProbeSSHHostKey(context.Background(), cfg.Host, cfg.Port)
	if err != nil || key != SSHHostKey(cfg.Trust.(testTrust)) {
		t.Fatalf("probe: %v", err)
	}
	if attempts.Load() != 0 {
		t.Fatal("probe authenticated")
	}
	trusted := cfg.Trust
	cfg.Trust = nil
	if _, err = DialSSH(context.Background(), cfg); !errors.Is(err, ErrSSHTrust) {
		t.Fatal(err)
	}
	other, _ := sshTestServer(t, nil)
	cfg.Trust = other.Trust
	if _, err = DialSSH(context.Background(), cfg); !errors.Is(err, ErrSSHTrust) {
		t.Fatal(err)
	}
	if attempts.Load() != 0 {
		t.Fatal("password sent before host verification")
	}
	cfg.Trust = trusted
	client, err := DialSSH(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	client.Close()
	if attempts.Load() != 1 {
		t.Fatal("trusted connection did not authenticate")
	}
}

func TestSSHHandshakeCancellation(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	closed := make(chan struct{})
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		io.Copy(io.Discard, conn)
		close(closed)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = connectSSH(ctx, listener.Addr().String(), &ssh.ClientConfig{HostKeyCallback: func(string, net.Addr, ssh.PublicKey) error { return ErrSSHTrust }})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("socket leaked")
	}
}

func TestSSHChannelOpenCancellation(t *testing.T) {
	cfg, _ := sshTestServer(t, func(channels <-chan ssh.NewChannel) {
		for range channels {
		}
	})
	client, err := DialSSH(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err = RunSSH(ctx, client, "true"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestSSHOutputBounded(t *testing.T) {
	var output sshOutput
	value := strings.Repeat("x", maxSSHOutput+1)
	if n, err := output.Write([]byte(value)); err != nil || n != len(value) || !output.overflow || output.Len() != maxSSHOutput {
		t.Fatal("output limit not enforced")
	}
	if _, err := output.Write([]byte("more")); err != nil || output.Len() != maxSSHOutput {
		t.Fatal("output grew past limit")
	}
}

func TestMarkerControlDoesNotAcquireOuterSSHLock(t *testing.T) {
	commands := make(chan string, 1)
	cfg, _ := sshTestServer(t, func(channels <-chan ssh.NewChannel) {
		for incoming := range channels {
			channel, requests, err := incoming.Accept()
			if err != nil {
				return
			}
			for request := range requests {
				if request.Type != "exec" {
					request.Reply(false, nil)
					continue
				}
				var command struct{ Command string }
				ssh.Unmarshal(request.Payload, &command)
				commands <- command.Command
				request.Reply(true, nil)
				io.Copy(io.Discard, channel)
				channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
				channel.Close()
				break
			}
		}
	})
	conn, err := DialSSH(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err = RunSSH(DetachedControlContext(context.Background()), conn, "true"); err != nil {
		t.Fatal(err)
	}
	if command := <-commands; command != "sh -s" {
		t.Fatalf("outer lock precedes marker script: %s", command)
	}
}
