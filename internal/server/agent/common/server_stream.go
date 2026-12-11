package common

import (
	"context"
	"errors"
	"io"
	"laz/internal/server/common/installationstreams"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"laz/internal/common/protocol"
	"laz/internal/common/util"
)

var (
	ErrAgentNodeNotConnected = errors.New("agent node is not connected")
	ErrAgentRequestPending   = errors.New("agent request is already pending")
	ErrAgentSessionReplaced  = errors.New("agent session was replaced")
)

type ServerStreamIO[In any, Out any] interface {
	Recv() (In, error)
	Send(Out) error
	Context() context.Context
}

type HelloIdentity struct {
	NodeID         util.UUID
	InstallationID util.UUID
	AgentType      string
}

type InstallationIdentity struct {
	Lifecycle string
	Streams   *installationstreams.Info
	ID        util.UUID
	NodeID    util.UUID
}

type ServerRouter[In any, Out any] interface {
	ParseHello(In) (HelloIdentity, bool)
	AuthenticateInstallation(context.Context, HelloIdentity) (InstallationIdentity, error)
	RequestID(In) util.UUID
	HandleMessage(context.Context, *StreamNode[In, Out], In)
}

type StreamHub[In any, Out any] struct {
	nodes sync.Map // util.UUID -> *StreamNode[In, Out]
}

type StreamNode[In any, Out any] struct {
	nodeID         util.UUID
	installationID util.UUID
	cancel         context.CancelFunc
	open           atomic.Bool
	done           chan struct{}
	closeOnce      sync.Once
	send           chan Out
	incoming       chan In
	pending        map[util.UUID]chan In
	mu             sync.Mutex
}

func NewStreamHub[In any, Out any]() *StreamHub[In, Out] {
	return &StreamHub[In, Out]{}
}

func NewStreamNode[In any, Out any](nodeID util.UUID, installationID util.UUID, cancel context.CancelFunc, sendBuffer int, incomingBuffer int) *StreamNode[In, Out] {
	if sendBuffer <= 0 {
		sendBuffer = 64
	}
	if incomingBuffer <= 0 {
		incomingBuffer = 128
	}
	node := &StreamNode[In, Out]{
		nodeID:         nodeID,
		installationID: installationID,
		cancel:         cancel,
		done:           make(chan struct{}),
		send:           make(chan Out, sendBuffer),
		incoming:       make(chan In, incomingBuffer),
		pending:        map[util.UUID]chan In{},
	}
	node.open.Store(true)
	return node
}

func (n *StreamNode[In, Out]) NodeID() util.UUID {
	if n == nil {
		return util.UUID{}
	}
	return n.nodeID
}

func (n *StreamNode[In, Out]) InstallationID() util.UUID {
	if n == nil {
		return util.UUID{}
	}
	return n.installationID
}

func (n *StreamNode[In, Out]) Done() <-chan struct{} {
	if n == nil {
		closed := make(chan struct{})
		close(closed)
		return closed
	}
	return n.done
}

func (n *StreamNode[In, Out]) Outgoing() <-chan Out {
	if n == nil {
		return nil
	}
	return n.send
}

func (n *StreamNode[In, Out]) Send(msg Out) {
	if !n.checkOpen() {
		return
	}
	select {
	case n.send <- msg:
	case <-n.done:
	default:
	}
}

func (n *StreamNode[In, Out]) Open() bool  { return n != nil && n.open.Load() }
func (n *StreamNode[In, Out]) MarkClosed() { n.open.Store(false) }
func (n *StreamNode[In, Out]) checkOpen() bool {
	if n == nil {
		return false
	}
	if !n.Open() {
		n.Close()
		return false
	}
	return true
}
func (n *StreamNode[In, Out]) Close() {
	if n == nil {
		return
	}
	n.MarkClosed()
	n.closeOnce.Do(func() {
		defer close(n.done)
		if n.cancel != nil {
			n.cancel()
		}
	})
}

func (h *StreamHub[In, Out]) Connect(stream ServerStreamIO[In, Out], router ServerRouter[In, Out]) error {
	first, err := receiveAgentHello(stream, AgentHelloTimeout)
	if err != nil {
		return err
	}
	if err := validateWireMessage(first); err != nil {
		return err
	}
	hello, ok := router.ParseHello(first)
	if !ok || hello.NodeID.IsZero() || hello.InstallationID.IsZero() || hello.AgentType == "" {
		return errors.New("agent hello with installation identity required")
	}
	installation, err := router.AuthenticateInstallation(stream.Context(), hello)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(stream.Context())
	defer cancel()
	node := NewStreamNode[In, Out](installation.NodeID, installation.ID, cancel, 64, 128)
	if err := installation.Streams.Register(node); err != nil {
		node.Close()
		return err
	}
	defer installation.Streams.Unregister(node)

	h.Register(installation.NodeID, node)
	defer h.Unregister(installation.NodeID, node)
	if ready, ok := router.(interface{ StreamReady(util.UUID, string) error }); ok {
		if err := ready.StreamReady(installation.NodeID, installation.Lifecycle); err != nil {
			return err
		}
	}

	errc := make(chan error, 2)
	go h.writeLoop(ctx, stream, node, errc)
	go h.readLoop(ctx, stream, node, errc)
	go h.processLoop(ctx, router, node)

	select {
	case err = <-errc:
	case <-node.done:
		return nil
	}
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

func receiveAgentHello[In any, Out any](stream ServerStreamIO[In, Out], timeout time.Duration) (In, error) {
	type result struct {
		message In
		err     error
	}
	// Returning from the RPC closes its transport stream and unblocks Recv.
	// Buffer the result so that this goroutine can also exit after a timeout.
	received := make(chan result, 1)
	go func() {
		message, err := stream.Recv()
		received <- result{message, err}
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case first := <-received:
		return first.message, first.err
	case <-timer.C:
		var zero In
		return zero, status.Error(codes.DeadlineExceeded, "agent hello timeout")
	case <-stream.Context().Done():
		var zero In
		return zero, status.FromContextError(stream.Context().Err()).Err()
	}
}

func (h *StreamHub[In, Out]) Request(ctx context.Context, nodeID util.UUID, requestID util.UUID, msg Out) (In, error) {

	var zero In
	node := h.Get(nodeID)
	if node == nil {
		return zero, ErrAgentNodeNotConnected
	}
	if expected, ok := ctx.Value(expectedInstallationKey{}).(util.UUID); ok && node.InstallationID() != expected {
		return zero, ErrAgentSessionReplaced
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if !node.checkOpen() {
		return zero, ErrAgentSessionReplaced
	}
	select {
	case <-node.done:
		return zero, ErrAgentSessionReplaced
	default:
	}

	ch := make(chan In, 1)
	node.mu.Lock()
	if _, exists := node.pending[requestID]; exists {
		node.mu.Unlock()
		return zero, ErrAgentRequestPending
	}
	node.pending[requestID] = ch
	node.mu.Unlock()
	defer func() {
		node.mu.Lock()
		if node.pending[requestID] == ch {
			delete(node.pending, requestID)
		}
		node.mu.Unlock()
	}()

	select {
	case node.send <- msg:
	case <-node.done:
		return zero, ErrAgentSessionReplaced
	case <-ctx.Done():
		return zero, ctx.Err()
	}
	waitCtx := ctx
	cancel := func() {}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		waitCtx, cancel = context.WithTimeout(ctx, 15*time.Second)
	}
	defer cancel()
	select {
	case res := <-ch:
		if !node.checkOpen() {
			return zero, ErrAgentSessionReplaced
		}
		return res, nil
	case <-node.done:
		return zero, ErrAgentSessionReplaced
	case <-waitCtx.Done():
		return zero, waitCtx.Err()
	}
}

func (h *StreamHub[In, Out]) Register(nodeID util.UUID, node *StreamNode[In, Out]) {
	previous, loaded := h.nodes.Swap(nodeID, node)
	if loaded {
		previous.(*StreamNode[In, Out]).Close()
	}
}

func (h *StreamHub[In, Out]) Unregister(nodeID util.UUID, node *StreamNode[In, Out]) {
	h.nodes.CompareAndDelete(nodeID, node)
	node.Close()
}

func (h *StreamHub[In, Out]) Get(nodeID util.UUID) *StreamNode[In, Out] {
	node, found := h.nodes.Load(nodeID)
	if !found {
		return nil
	}
	return node.(*StreamNode[In, Out])
}

func (h *StreamHub[In, Out]) HandleIncoming(ctx context.Context, router ServerRouter[In, Out], node *StreamNode[In, Out], msg In) {
	select {
	case <-node.done:
		return
	default:
	}
	if !node.checkOpen() {
		return
	}
	if err := validateWireMessage(msg); err != nil {
		return
	}
	if preparer, ok := router.(interface {
		PrepareIncoming(context.Context, *StreamNode[In, Out], In) (In, bool)
	}); ok {
		var accepted bool
		msg, accepted = preparer.PrepareIncoming(ctx, node, msg)
		if !accepted {
			return
		}
	}
	requestID := router.RequestID(msg)
	if !requestID.IsZero() {
		node.mu.Lock()
		ch := node.pending[requestID]
		node.mu.Unlock()
		if ch != nil {
			// Unjournaled responses (for example diagnostics) must not block
			// the stream on a duplicate.
			select {
			case ch <- msg:
			default:
			}
			return
		}
	}
	router.HandleMessage(ctx, node, msg)
}

func (h *StreamHub[In, Out]) writeLoop(ctx context.Context, stream ServerStreamIO[In, Out], node *StreamNode[In, Out], errc chan<- error) {
	for {
		select {
		case msg := <-node.send:
			if !node.checkOpen() {
				return
			}
			if err := stream.Send(msg); err != nil {
				errc <- err
				return
			}
		case <-ctx.Done():
			return
		case <-node.done:
			return
		}
	}
}

func (h *StreamHub[In, Out]) readLoop(ctx context.Context, stream ServerStreamIO[In, Out], node *StreamNode[In, Out], errc chan<- error) {
	for {
		msg, err := stream.Recv()
		if !node.checkOpen() {
			return
		}
		if err != nil {
			errc <- err
			return
		}
		if err := validateWireMessage(msg); err != nil {
			errc <- err
			return
		}
		select {
		case node.incoming <- msg:
		case <-ctx.Done():
			return
		case <-node.done:
			return
		}
	}
}

func validateWireMessage(message any) error {
	if wire, ok := message.(proto.Message); ok {
		return protocol.ValidateUUIDs(wire)
	}
	return nil
}

func (h *StreamHub[In, Out]) processLoop(ctx context.Context, router ServerRouter[In, Out], node *StreamNode[In, Out]) {
	for {
		select {
		case msg := <-node.incoming:
			h.HandleIncoming(ctx, router, node, msg)
		case <-ctx.Done():
			return
		case <-node.done:
			return
		}
	}
}
