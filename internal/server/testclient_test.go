package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cuzup/tiktactoe/internal/protocol"
)

// discardLog is a logger that throws everything away, so tests stay quiet.
var discardLog = slog.New(slog.DiscardHandler)

// syncBuffer is a bytes.Buffer safe to write from the server's goroutines
// while the test reads it, for checking log output.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write appends p under the lock (slog handlers call it).
//
// Example:
//
//	log := slog.New(slog.NewTextHandler(&buf, nil))
func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// String returns everything written so far.
//
// Example:
//
//	strings.Contains(buf.String(), "game over")
func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// testServer is a real Server running on free local ports: TCP on addr
// and WebSocket on wsURL.
type testServer struct {
	*Server
	addr   string // TCP, e.g. "127.0.0.1:43127"
	wsURL  string // WebSocket, e.g. "ws://127.0.0.1:43128/ws"
	cancel context.CancelFunc
	served chan error // receives Serve's result when it returns
}

// startServer runs a real Server on a free local port. The server is
// stopped, and must finish, when the test ends.
//
// Example:
//
//	ts := startServer(t, testConfig())
//	c := dial(t, ts.addr)
func startServer(t *testing.T, cfg Config) *testServer {
	t.Helper()
	return startServerLog(t, cfg, discardLog)
}

// startServerLog is startServer with a chosen logger, for tests that check
// what the server logs.
//
// Example:
//
//	var buf syncBuffer
//	ts := startServerLog(t, cfg, slog.New(slog.NewTextHandler(&buf, nil)))
func startServerLog(t *testing.T, cfg Config, log *slog.Logger) *testServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	wsLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ts := &testServer{
		Server: New(cfg, log),
		addr:   ln.Addr().String(),
		wsURL:  "ws://" + wsLn.Addr().String() + "/ws",
		cancel: cancel,
		served: make(chan error, 1),
	}
	go func() { ts.served <- ts.ServeWithWS(ctx, ln, wsLn) }()

	t.Cleanup(func() {
		if err := ts.stop(); err != nil {
			t.Errorf("stopping server: %v", err)
		}
	})
	return ts
}

// stop cancels the server and waits for Serve to return, giving back its
// error. Calling it again returns nil.
//
// Example:
//
//	if err := ts.stop(); err != nil { t.Fatal(err) }
func (ts *testServer) stop() error {
	ts.cancel()
	select {
	case err, ok := <-ts.served:
		if ok {
			close(ts.served)
		}
		return err
	case <-time.After(testTimeout):
		return errors.New("server did not stop in time")
	}
}

// testClient is a tiny scripted client for integration tests. It is NOT
// the real client (that's internal/client): it just sends what the test
// says and lets the test check each message the server sends back.
type testClient struct {
	t    *testing.T
	name string // set by hello
	conn net.Conn
	enc  *protocol.Encoder
	msgs chan protocol.Msg // server messages; closed when the connection ends
}

// dial connects a testClient to a running server at addr.
//
// Example:
//
//	c := dial(t, addr)
//	c.hello("ann") // sends hello, expects welcome
func dial(t *testing.T, addr string) *testClient {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	return wrapClient(t, conn)
}

// dialWS connects a testClient over WebSocket, like a browser would. It
// reuses the server's wsConn adapter on the client side, so the test
// client code is the same as for TCP.
//
// Example:
//
//	c := dialWS(t, ts.wsURL)
//	c.hello("ann") // over WebSocket this time
func dialWS(t *testing.T, url string) *testClient {
	t.Helper()
	ws, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", url, err)
	}
	return wrapClient(t, newWSConn(ws))
}

// pipePlayer creates a started Player with the given ID on one end of an
// in-memory connection, and a testClient on the other end. Used to test
// the matchmaker and session without a real server.
//
// Example:
//
//	p, c := pipePlayer(t, 1)
//	p.Send(protocol.NewWaiting())
//	c.expect(protocol.TypeWaiting)
func pipePlayer(t *testing.T, id uint64) (*Player, *testClient) {
	t.Helper()
	serverEnd, clientEnd := net.Pipe()
	p := newPlayer(id, serverEnd, testConfig(), discardLog)
	p.Name = fmt.Sprintf("p%d", id)
	p.start()
	t.Cleanup(func() {
		p.Close(nil)
		p.wait()
	})
	return p, wrapClient(t, clientEnd)
}

// wrapClient turns any connection into a testClient. A background
// goroutine decodes everything the server sends into c.msgs. The
// connection is closed when the test ends.
//
// Example:
//
//	c := wrapClient(t, conn)
//	c.expect(protocol.TypeWelcome)
func wrapClient(t *testing.T, conn net.Conn) *testClient {
	t.Helper()
	c := &testClient{
		t:    t,
		conn: conn,
		enc:  protocol.NewEncoder(conn),
		msgs: make(chan protocol.Msg, 64),
	}
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		defer close(c.msgs)
		dec := protocol.NewDecoder(conn)
		for {
			m, err := dec.Decode()
			if err != nil {
				return
			}
			c.msgs <- m
		}
	}()
	t.Cleanup(func() {
		conn.Close()
		for range c.msgs { // let the reader finish even if msgs is full
		}
		<-readerDone
	})
	return c
}

// send writes one message to the server.
//
// Example:
//
//	c.send(protocol.NewMove(4))
func (c *testClient) send(m protocol.Msg) {
	c.t.Helper()
	if err := c.enc.Encode(m); err != nil {
		c.t.Fatalf("send %s: %v", m.Type, err)
	}
}

// sendRaw writes raw bytes, for testing input that isn't valid JSON.
//
// Example:
//
//	c.sendRaw("not json\n")
func (c *testClient) sendRaw(s string) {
	c.t.Helper()
	if _, err := c.conn.Write([]byte(s)); err != nil {
		c.t.Fatalf("sendRaw: %v", err)
	}
}

// next returns the next message from the server, failing the test if none
// arrives within testTimeout. ok is false if the connection closed.
//
// Example:
//
//	m, ok := c.next() // m.Type == "waiting", ok == true
func (c *testClient) next() (protocol.Msg, bool) {
	c.t.Helper()
	select {
	case m, ok := <-c.msgs:
		return m, ok
	case <-time.After(testTimeout):
		c.t.Fatal("no message from server in time")
		return protocol.Msg{}, false
	}
}

// expect returns the next message and fails the test unless it has the
// given type.
//
// Example:
//
//	ms := c.expect(protocol.TypeMatchStart) // ms.You == "X" or "O"
func (c *testClient) expect(typ protocol.MsgType) protocol.Msg {
	c.t.Helper()
	m, ok := c.next()
	if !ok {
		c.t.Fatalf("connection closed, want %s", typ)
	}
	if m.Type != typ {
		c.t.Fatalf("got %+v, want type %s", m, typ)
	}
	return m
}

// expectError expects an error message with the given code.
//
// Example:
//
//	c.send(protocol.NewMove(4)) // cell already taken
//	c.expectError(protocol.CodeCellTaken)
func (c *testClient) expectError(code protocol.Code) protocol.Msg {
	c.t.Helper()
	m := c.expect(protocol.TypeError)
	if m.Code != code {
		c.t.Fatalf("error code %q (%s), want %q", m.Code, m.Text, code)
	}
	return m
}

// expectClosed expects the server to close the connection, skipping any
// messages that arrive first.
//
// Example:
//
//	c.expectError(protocol.CodeBadVersion)
//	c.expectClosed()
func (c *testClient) expectClosed() {
	c.t.Helper()
	for {
		if _, ok := c.next(); !ok {
			return
		}
	}
}

// hello does the handshake and returns the player ID from welcome.
//
// Example:
//
//	id := c.hello("ann") // id == 1 for the first client
func (c *testClient) hello(name string) uint64 {
	c.t.Helper()
	c.name = name
	c.send(protocol.NewHello(name))
	return c.expect(protocol.TypeWelcome).PlayerID
}

// pairUp connects two clients and waits until they're matched. It
// returns them as (X, O), whichever way the server chose.
//
// Example:
//
//	x, o := pairUp(t, addr) // x got match_start{you:"X"}, o got {you:"O"}
func pairUp(t *testing.T, addr string) (x, o *testClient) {
	t.Helper()
	a := dial(t, addr)
	a.hello("ann")
	a.expect(protocol.TypeWaiting)

	b := dial(t, addr)
	b.hello("bob")

	msA := a.expect(protocol.TypeMatchStart)
	msB := b.expect(protocol.TypeMatchStart)
	if msA.GameID == 0 || msA.GameID != msB.GameID {
		t.Fatalf("game IDs %d and %d, want the same non-zero ID", msA.GameID, msB.GameID)
	}
	if msA.TurnTimeoutMs <= 0 || msA.TurnTimeoutMs != msB.TurnTimeoutMs {
		t.Fatalf("turn_timeout_ms %d and %d, want the same positive value", msA.TurnTimeoutMs, msB.TurnTimeoutMs)
	}
	if msA.Opponent != "bob" || msB.Opponent != "ann" {
		t.Fatalf("opponents %q and %q, want bob and ann", msA.Opponent, msB.Opponent)
	}
	switch {
	case msA.You == "X" && msB.You == "O":
		return a, b
	case msA.You == "O" && msB.You == "X":
		return b, a
	default:
		t.Fatalf("marks %q and %q, want one X and one O", msA.You, msB.You)
		return nil, nil
	}
}

// close hangs up, like a client being killed.
//
// Example:
//
//	c.close() // the server sees EOF
func (c *testClient) close() { c.conn.Close() }
