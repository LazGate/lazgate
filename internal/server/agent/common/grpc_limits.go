package common

import (
	"errors"
	"net"
	"sync"
	"time"

	"google.golang.org/grpc"
)

const (
	GRPCMaxConcurrentStreams = 4
	GRPCHandshakeTimeout     = 10 * time.Second
	AgentHelloTimeout        = 10 * time.Second
)

func GRPCResourceOptions() []grpc.ServerOption {
	return []grpc.ServerOption{
		grpc.ConnectionTimeout(GRPCHandshakeTimeout),
		grpc.MaxConcurrentStreams(GRPCMaxConcurrentStreams),
	}
}

type connectionLimitListener struct {
	net.Listener
	slots chan struct{}
}

// LimitGRPCConnections counts TCP connections, including unfinished handshakes.
// Excess connections are closed without disturbing existing sessions.
func LimitGRPCConnections(listener net.Listener, limit int) (net.Listener, error) {
	if limit <= 0 {
		return nil, errors.New("agent grpc connection limit must be positive")
	}
	return &connectionLimitListener{Listener: listener, slots: make(chan struct{}, limit)}, nil
}

func (l *connectionLimitListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		select {
		case l.slots <- struct{}{}:
			return &limitedConnection{Conn: conn, release: func() { <-l.slots }}, nil
		default:
			_ = conn.Close()
		}
	}
}

type limitedConnection struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *limitedConnection) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.release)
	return err
}
