package server

import (
	"errors"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"github.com/cuzup/tiktactoe/internal/protocol"
)

// testTimeout is how long tests wait for something that should happen
// almost instantly before declaring failure.
const testTimeout = 2 * time.Second

// testConfig returns settings with short timeouts so tests run fast but
// still leave plenty of room on a slow machine.
//
// Example:
//
//	cfg := testConfig()
//	cfg.WriteTimeout // 500ms
func testConfig() Config {
	cfg := DefaultConfig()
	cfg.IdleTimeout = 5 * time.Second
	cfg.WriteTimeout = 500 * time.Millisecond
	return cfg
}

// newPipePlayer creates a started Player on one end of an in-memory
// connection (net.Pipe) and returns the other end for the test to act as
// the client. Everything is cleaned up when the test ends.
//
// Example:
//
//	p, client := newPipePlayer(t, testConfig())
//	client.Write([]byte(`{"type":"quit"}` + "\n")) // arrives on p.In()
func newPipePlayer(t *testing.T, cfg Config) (*Player, net.Conn) {
	t.Helper()
	serverEnd, clientEnd := net.Pipe()
	p := newPlayer(1, serverEnd, cfg, discardLog)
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
	p, client := newPipePlayer(t, testConfig())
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
	p, client := newPipePlayer(t, testConfig())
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
	p, client := newPipePlayer(t, testConfig())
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
	p, _ := newPipePlayer(t, testConfig())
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

// TestPlayerSlowClient checks that a client which never reads is closed
// once its send buffer is full, instead of blocking the sender.
//
// Example:
//
//	20 Sends to a client that never reads → some Send returns false,
//	player closed with errSlow
func TestPlayerSlowClient(t *testing.T) {
	p, _ := newPipePlayer(t, testConfig()) // the client end is never read

	rejected := false
	for range 20 { // 1 stuck in writeLoop + outCap queued, then full
		if !p.Send(protocol.NewWaiting()) {
			rejected = true
		}
	}
	if !rejected {
		t.Fatal("all 20 Sends succeeded; want the buffer to fill up")
	}
	waitDone(t, p)
	if !errors.Is(p.Err(), errSlow) {
		t.Fatalf("Err() = %v, want errSlow", p.Err())
	}
}

// TestPlayerFlood checks that a client sending messages faster than anyone
// reads them is closed once In() is full.
//
// Example:
//
//	client sends 100 moves, nobody reads In() → closed with errFlood
func TestPlayerFlood(t *testing.T) {
	p, client := newPipePlayer(t, testConfig())

	go io.Copy(io.Discard, client) // read the error reply so writes don't stall
	go func() {
		enc := protocol.NewEncoder(client)
		for range 100 {
			if enc.Encode(protocol.NewMove(0)) != nil {
				return // server hung up, as expected
			}
		}
	}()

	waitDone(t, p)
	if !errors.Is(p.Err(), errFlood) {
		t.Fatalf("Err() = %v, want errFlood", p.Err())
	}
}

// TestPlayerIdleTimeout checks that a client that stays silent longer than
// IdleTimeout is closed.
//
// Example:
//
//	IdleTimeout 50ms, client says nothing → closed after ~50ms
func TestPlayerIdleTimeout(t *testing.T) {
	cfg := testConfig()
	cfg.IdleTimeout = 50 * time.Millisecond
	p, _ := newPipePlayer(t, cfg)

	waitDone(t, p)
	if !errors.Is(p.Err(), os.ErrDeadlineExceeded) {
		t.Fatalf("Err() = %v, want os.ErrDeadlineExceeded", p.Err())
	}
}

// TestPlayerDrainsOnClose checks that messages sent just before Close
// still reach the client, and then the connection ends.
//
// Example:
//
//	Send(state), Send(game_over), Close → client reads state, game_over, EOF
func TestPlayerDrainsOnClose(t *testing.T) {
	p, client := newPipePlayer(t, testConfig())

	p.Send(protocol.NewState(".........", "X", nil))
	p.Send(protocol.NewGameOver(protocol.ResultWin, protocol.ReasonLine, "XXX......"))
	p.Close(errors.New("game finished"))

	client.SetReadDeadline(time.Now().Add(testTimeout))
	dec := protocol.NewDecoder(client)
	for _, want := range []protocol.MsgType{protocol.TypeState, protocol.TypeGameOver} {
		m, err := dec.Decode()
		if err != nil || m.Type != want {
			t.Fatalf("client got %+v, %v; want %s", m, err, want)
		}
	}
	if _, err := dec.Decode(); !errors.Is(err, io.EOF) {
		t.Fatalf("after drain: %v, want io.EOF", err)
	}
}

// TestPlayerBadJSON checks that an unreadable line gets an error reply
// with code bad_message, then the connection is closed.
//
// Example:
//
//	client: "hello\n" → server: {"type":"error","code":"bad_message",...}, EOF
func TestPlayerBadJSON(t *testing.T) {
	p, client := newPipePlayer(t, testConfig())
	go client.Write([]byte("hello\n"))

	client.SetReadDeadline(time.Now().Add(testTimeout))
	m, err := protocol.NewDecoder(client).Decode()
	if err != nil || m.Type != protocol.TypeError || m.Code != protocol.CodeBadMessage {
		t.Fatalf("client got %+v, %v; want error bad_message", m, err)
	}
	waitDone(t, p)
	if !errors.Is(p.Err(), protocol.ErrBadJSON) {
		t.Fatalf("Err() = %v, want ErrBadJSON", p.Err())
	}
}
