package common

import (
	"context"
	"laz/internal/common/util"
	"laz/internal/server/common/installationstreams"
	"sync/atomic"
	"testing"
	"time"
)

type revocationRouter struct {
	calls         atomic.Int32
	dispatched    atomic.Int32
	hello         HelloIdentity
	info          *installationstreams.Info
	authenticated chan struct{}
	resume        chan struct{}
}

func (r *revocationRouter) ParseHello(int) (HelloIdentity, bool) { return r.hello, true }
func (r *revocationRouter) AuthenticateInstallation(context.Context, HelloIdentity) (InstallationIdentity, error) {
	r.calls.Add(1)
	if r.authenticated != nil {
		close(r.authenticated)
		<-r.resume
	}
	return InstallationIdentity{ID: r.hello.InstallationID, NodeID: r.hello.NodeID, Streams: r.info}, nil
}
func (*revocationRouter) RequestID(int) util.UUID { return util.UUID{} }
func (r *revocationRouter) HandleMessage(context.Context, *StreamNode[int, int], int) {
	r.dispatched.Add(1)
}

type revocationStream struct {
	ctx                context.Context
	incoming, outgoing chan int
}

func (s *revocationStream) Context() context.Context { return s.ctx }
func (s *revocationStream) Recv() (int, error) {
	select {
	case v := <-s.incoming:
		return v, nil
	case <-s.ctx.Done():
		return 0, s.ctx.Err()
	}
}
func (s *revocationStream) Send(v int) error {
	select {
	case s.outgoing <- v:
		return nil
	case <-s.ctx.Done():
		return s.ctx.Err()
	}
}

func TestInstallationDisableClosesIdleStreamWithoutReauthentication(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	registry := &installationstreams.Registry{}
	id := util.New()
	if err := registry.Activate(id, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	router := &revocationRouter{hello: HelloIdentity{NodeID: util.New(), InstallationID: id, AgentType: "test"}, info: registry.Lookup(id)}
	stream := &revocationStream{ctx: ctx, incoming: make(chan int, 4), outgoing: make(chan int, 4)}
	stream.incoming <- 1
	hub := NewStreamHub[int, int]()
	done := make(chan error, 1)
	go func() { done <- hub.Connect(stream, router) }()
	var node *StreamNode[int, int]
	for node == nil {
		node = hub.Get(router.hello.NodeID)
		if ctx.Err() != nil {
			t.Fatal("not registered")
		}
		time.Sleep(time.Millisecond)
	}
	for i := 0; i < 3; i++ {
		stream.incoming <- 2
		node.Send(3)
	}
	for router.dispatched.Load() != 3 || len(stream.outgoing) != 3 {
		if ctx.Err() != nil {
			t.Fatal("traffic not processed")
		}
		time.Sleep(time.Millisecond)
	}
	if router.calls.Load() != 1 {
		t.Fatal("traffic reauthenticated installation")
	}
	pending := make(chan error, 1)
	go func() { _, err := hub.Request(ctx, router.hello.NodeID, util.New(), 5); pending <- err }()
	for len(stream.outgoing) != 4 {
		if ctx.Err() != nil {
			t.Fatal("pending command not sent")
		}
		time.Sleep(time.Millisecond)
	}
	if err := registry.Disable([]util.UUID{id}, func() error {
		if node.Open() {
			t.Error("stream not marked before persistence")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// No further traffic is needed to terminate the idle Connect handler.
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("disabled idle stream remained connected")
	}
	select {
	case err := <-pending:
		if err == nil {
			t.Fatal("disabled stream completed pending request")
		}
	case <-ctx.Done():
		t.Fatal("pending request did not stop")
	}
	node.Send(4)
	hub.HandleIncoming(ctx, router, node, 4)
	if node.Open() || router.dispatched.Load() != 3 || len(stream.outgoing) != 4 || router.calls.Load() != 1 {
		t.Fatal("disabled stream exchanged traffic or reauthenticated")
	}
}

func TestInstallationDisableRejectsLateRegistration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	registry := &installationstreams.Registry{}
	id := util.New()
	if err := registry.Activate(id, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	router := &revocationRouter{hello: HelloIdentity{NodeID: util.New(), InstallationID: id, AgentType: "test"}, info: registry.Lookup(id), authenticated: make(chan struct{}), resume: make(chan struct{})}
	stream := &revocationStream{ctx: ctx, incoming: make(chan int, 1), outgoing: make(chan int, 1)}
	stream.incoming <- 1
	hub := NewStreamHub[int, int]()
	done := make(chan error, 1)
	go func() { done <- hub.Connect(stream, router) }()
	<-router.authenticated
	if err := registry.Disable([]util.UUID{id}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	close(router.resume)
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("late registration accepted")
		}
	case <-ctx.Done():
		t.Fatal("late registration blocked")
	}
	if hub.Get(router.hello.NodeID) != nil || registry.Lookup(id) != nil {
		t.Fatal("late registration recreated installation")
	}
}
