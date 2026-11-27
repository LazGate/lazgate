package common

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestHelloTimeoutAndCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stream := &revocationStream{ctx: ctx, incoming: make(chan int), outgoing: make(chan int)}
	if _, err := receiveAgentHello(stream, 20*time.Millisecond); status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("missing hello: %v", err)
	}
	cancel()
	if _, err := receiveAgentHello(stream, time.Hour); status.Code(err) != codes.Canceled && !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled hello: %v", err)
	}
}

func TestConnectionLimitReleasesSlots(t *testing.T) {
	raw, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	listener, err := LimitGRPCConnections(raw, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LimitGRPCConnections(raw, 0); err == nil {
		t.Fatal("zero limit accepted")
	}
	dial := func() net.Conn {
		t.Helper()
		c, err := net.DialTimeout("tcp", raw.Addr().String(), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	first := dial()
	accepted, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer accepted.Close()
	next := make(chan net.Conn, 1)
	go func() { c, _ := listener.Accept(); next <- c }()
	rejected := dial()
	_ = rejected.SetReadDeadline(time.Now().Add(time.Second))
	var b [1]byte
	if _, err := rejected.Read(b[:]); err == nil {
		t.Fatal("excess connection not closed")
	} else if timeout, ok := err.(net.Error); ok && timeout.Timeout() {
		t.Fatal("excess connection queued instead of rejected")
	}
	if _, err := accepted.Write([]byte{7}); err != nil {
		t.Fatal(err)
	}
	_ = first.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := first.Read(b[:]); err != nil || b[0] != 7 {
		t.Fatal("existing connection disrupted", err)
	}
	accepted.Close()
	accepted.Close() // Release only once.
	dial()
	select {
	case c := <-next:
		if c == nil {
			t.Fatal("slot was not reusable")
		}
		c.Close()
	case <-time.After(time.Second):
		t.Fatal("slot not released")
	}
}
