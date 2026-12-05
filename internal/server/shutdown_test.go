package server

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/cuzup/tiktactoe/internal/protocol"
)

// expectShutdown checks a client is told the server is stopping and is
// then disconnected.
//
// Example:
//
//	expectShutdown(t, c) // game_over{reason:"shutdown"}, then EOF
func expectShutdown(t *testing.T, c *testClient) {
	t.Helper()
	m := c.expect(protocol.TypeGameOver)
	if m.Reason != protocol.ReasonShutdown {
		t.Fatalf("%s: game_over reason = %q, want shutdown", c.name, m.Reason)
	}
	c.expectClosed()
}

// TestShutdownTellsEveryone stops the server while players are in every
// stage (mid-game, after a game, waiting) and checks each one is told, and
// that Serve returns cleanly.
//
// Example:
//
//	game A mid-game, game B finished, cid waiting → stop
//	→ all five get game_over{shutdown} and are disconnected
func TestShutdownTellsEveryone(t *testing.T) {
	ts := startServer(t, testConfig())

	x1, o1 := startGame(t, ts.addr) // stays mid-game
	x1.send(protocol.NewMove(4))
	x1.expect(protocol.TypeState)
	o1.expect(protocol.TypeState)

	x2, o2 := startGame(t, ts.addr) // finishes, then sits in post-game
	finishQuickGame(t, x2, o2)

	c := dial(t, ts.addr) // waiting for an opponent
	c.hello("cid")
	c.expect(protocol.TypeWaiting)

	if err := ts.stop(); err != nil {
		t.Fatalf("Serve returned %v, want nil", err)
	}
	for _, cl := range []*testClient{x1, o1, x2, o2, c} {
		expectShutdown(t, cl)
	}
}

// pipeListener is a net.Listener that hands out in-memory connections, so
// a test fully controls the client side (including never reading).
type pipeListener struct {
	conns  chan net.Conn
	closed chan struct{}
}

// newPipeListener makes an empty listener.
//
// Example:
//
//	ln := newPipeListener()
//	go srv.Serve(ctx, ln)
//	client := ln.dial() // the server accepts the other end
func newPipeListener() *pipeListener {
	return &pipeListener{conns: make(chan net.Conn), closed: make(chan struct{})}
}

// dial creates a connection pair, gives one end to Accept and returns the
// other end to the caller.
//
// Example:
//
//	client := ln.dial()
func (l *pipeListener) dial() net.Conn {
	serverEnd, clientEnd := net.Pipe()
	l.conns <- serverEnd
	return clientEnd
}

// Accept waits for the next dial, or fails once the listener is closed.
//
// Example:
//
//	conn, err := ln.Accept() // after ln.Close(): err is net.ErrClosed
func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

// Close stops Accept. Safe to call more than once.
//
// Example:
//
//	ln.Close()
func (l *pipeListener) Close() error {
	select {
	case <-l.closed:
	default:
		close(l.closed)
	}
	return nil
}

// Addr returns a placeholder address.
//
// Example:
//
//	ln.Addr().String() // "pipe"
func (l *pipeListener) Addr() net.Addr { return pipeAddr{} }

// pipeAddr is the placeholder address of a pipeListener.
type pipeAddr struct{}

// Network names the kind of address.
//
// Example:
//
//	pipeAddr{}.Network() // "pipe"
func (pipeAddr) Network() string { return "pipe" }

// String gives the address as text.
//
// Example:
//
//	pipeAddr{}.String() // "pipe"
func (pipeAddr) String() string { return "pipe" }

// TestShutdownGraceForceCloses checks the last resort: a client that stops
// reading blocks the final game_over write, so after ShutdownGrace the
// server force-closes it and Serve reports ErrGraceExceeded.
//
// Example:
//
//	WriteTimeout 10s, ShutdownGrace 100ms, client never reads the shutdown
//	→ Serve returns ErrGraceExceeded after ~100ms (not 10s)
func TestShutdownGraceForceCloses(t *testing.T) {
	cfg := testConfig()
	cfg.WriteTimeout = 10 * time.Second
	cfg.ShutdownGrace = 100 * time.Millisecond
	srv := New(cfg, discardLog)
	ln := newPipeListener()

	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ctx, ln) }()

	client := ln.dial()
	defer client.Close()
	client.SetDeadline(time.Now().Add(testTimeout))
	enc, dec := protocol.NewEncoder(client), protocol.NewDecoder(client)
	if err := enc.Encode(protocol.NewHello("ann")); err != nil {
		t.Fatal(err)
	}
	for _, want := range []protocol.MsgType{protocol.TypeWelcome, protocol.TypeWaiting} {
		if m, err := dec.Decode(); err != nil || m.Type != want {
			t.Fatalf("got %+v, %v; want %s", m, err, want)
		}
	}
	// From here the client reads nothing, so the shutdown message can't be
	// delivered: net.Pipe has no buffer.

	start := time.Now()
	cancel()
	select {
	case err := <-served:
		if !errors.Is(err, ErrGraceExceeded) {
			t.Fatalf("Serve returned %v, want ErrGraceExceeded", err)
		}
		if took := time.Since(start); took > 2*time.Second {
			t.Fatalf("Serve took %v to return, want about ShutdownGrace", took)
		}
	case <-time.After(testTimeout):
		t.Fatal("Serve did not return")
	}
}
