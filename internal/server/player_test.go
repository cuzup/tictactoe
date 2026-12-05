package server

import (
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/cuzup/tiktactoe/internal/protocol"
)

// testTimeout is how long tests wait for something that should happen
// almost instantly before declaring failure.
const testTimeout = 2 * time.Second

// newPipePlayer creates a started Player on one end of an in-memory
// connection (net.Pipe) and returns the other end for the test to act as
// the client. Everything is cleaned up when the test ends.
//
// Example:
//
//	p, client := newPipePlayer(t)
//	client.Write([]byte(`{"type":"quit"}` + "\n")) // arrives on p.In()
func newPipePlayer(t *testing.T) (*Player, net.Conn) {
	t.Helper()
	serverEnd, clientEnd := net.Pipe()
	p := newPlayer(1, serverEnd)
	p.start()
	t.Cleanup(func() {
		clientEnd.Close()
		p.Close(nil)
		p.wait()
	})
	return p, clientEnd
}

// waitDone fails the test if p isn't closed within testTimeout.
//
// Example:
//
//	client.Close()
//	waitDone(t, p) // readLoop saw EOF and closed the player
func waitDone(t *testing.T, p *Player) {
	t.Helper()
	select {
	case <-p.Done():
	case <-time.After(testTimeout):
		t.Fatal("player was not closed in time")
	}
}

// TestPlayerReceives checks that a line written by the client arrives as a
// decoded message on In().
//
// Example:
//
//	client: {"type":"move","cell":4} → p.In(): Msg{Type: move, Cell: 4}
func TestPlayerReceives(t *testing.T) {
	p, client := newPipePlayer(t)
	go protocol.NewEncoder(client).Encode(protocol.NewMove(4))

	select {
	case m := <-p.In():
		if m.Type != protocol.TypeMove || m.Cell == nil || *m.Cell != 4 {
			t.Fatalf("got %+v, want move 4", m)
		}
	case <-time.After(testTimeout):
		t.Fatal("no message on In()")
	}
}

// TestPlayerSends checks that Send delivers a message to the client.
//
// Example:
//
//	p.Send(waiting) → client reads {"type":"waiting"}
func TestPlayerSends(t *testing.T) {
	p, client := newPipePlayer(t)
	if !p.Send(protocol.NewWaiting()) {
		t.Fatal("Send returned false on an open player")
	}
	client.SetReadDeadline(time.Now().Add(testTimeout))
	m, err := protocol.NewDecoder(client).Decode()
	if err != nil || m.Type != protocol.TypeWaiting {
		t.Fatalf("client got %+v, %v; want waiting", m, err)
	}
}

// TestPlayerClientHangsUp checks that closing the client's end closes the
// player, with io.EOF as the reason.
//
// Example:
//
//	client.Close() → <-p.Done() fires, p.Err() == io.EOF
func TestPlayerClientHangsUp(t *testing.T) {
	p, client := newPipePlayer(t)
	client.Close()
	waitDone(t, p)
	if !errors.Is(p.Err(), io.EOF) {
		t.Fatalf("Err() = %v, want io.EOF", p.Err())
	}
}

// TestPlayerCloseTwice checks that Close can be called repeatedly, even at
// the same time from several goroutines, and keeps the first reason.
//
// Example:
//
//	p.Close(first); p.Close(second) → no panic, p.Err() == first
func TestPlayerCloseTwice(t *testing.T) {
	p, _ := newPipePlayer(t)
	first := errors.New("first")

	p.Close(first)
	for range 10 {
		go p.Close(errors.New("later"))
	}
	p.Close(nil)

	waitDone(t, p)
	if p.Err() != first {
		t.Fatalf("Err() = %v, want %v", p.Err(), first)
	}
	if p.Send(protocol.NewWaiting()) {
		t.Fatal("Send on a closed player returned true")
	}
}
