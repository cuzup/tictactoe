package server

import (
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cuzup/tiktactoe/internal/protocol"
)

// TestWSHandshake checks a WebSocket client gets the same handshake as a
// TCP client.
//
// Example:
//
//	ws: hello → welcome, then waiting
func TestWSHandshake(t *testing.T) {
	c := dialWS(t, startServer(t, testConfig()).wsURL)
	if id := c.hello("ann"); id == 0 {
		t.Fatal("player ID 0, want non-zero")
	}
	c.expect(protocol.TypeWaiting)
}

// TestWSPlaysTCP checks a browser-style player and an nc-style player meet
// in the same matchmaker and finish a game together.
//
// Example:
//
//	ann over WebSocket waits; bob over TCP joins → match, X wins top row
func TestWSPlaysTCP(t *testing.T) {
	ts := startServer(t, testConfig())
	a := dialWS(t, ts.wsURL)
	a.hello("ann")
	a.expect(protocol.TypeWaiting)
	b := dial(t, ts.addr)
	b.hello("bob")

	x, o := a, b
	if a.expect(protocol.TypeMatchStart).You == "O" {
		x, o = b, a
	}
	b.expect(protocol.TypeMatchStart)
	x.expect(protocol.TypeState)
	o.expect(protocol.TypeState)

	finishQuickGame(t, x, o)
}

// TestWSMessageWithoutNewline checks a browser may send each message as
// its own WebSocket message with no trailing "\n": the server treats
// every WebSocket message as one line.
//
// Example:
//
//	ws.send(`{"type":"hello",...}`) (no "\n") → welcome
func TestWSMessageWithoutNewline(t *testing.T) {
	ts := startServer(t, testConfig())
	ws, _, err := websocket.DefaultDialer.Dial(ts.wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	ws.SetReadDeadline(time.Now().Add(testTimeout))

	if err := ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"hello","name":"ann","version":1}`)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"welcome"`, `"waiting"`} {
		_, data, err := ws.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), want) || !strings.HasSuffix(string(data), "\n") {
			t.Fatalf("got %q, want a %s line ending in \\n", data, want)
		}
	}
}

// TestWSOrigin checks browsers from unknown websites are refused, while
// the allowed web app and non-browser clients get in.
//
// Example:
//
//	Origin http://localhost:3000 → 101 Switching Protocols
//	Origin https://evil.test     → 403 Forbidden
func TestWSOrigin(t *testing.T) {
	ts := startServer(t, testConfig()) // WSOrigins default: localhost:3000, 127.0.0.1:3000
	tests := []struct {
		origin string
		ok     bool
	}{
		{"", true},
		{"http://localhost:3000", true},
		{"http://127.0.0.1:3000", true},
		{"https://evil.test", false},
		{"http://localhost:3001", false},
	}
	for _, tt := range tests {
		h := http.Header{}
		if tt.origin != "" {
			h.Set("Origin", tt.origin)
		}
		ws, resp, err := websocket.DefaultDialer.Dial(ts.wsURL, h)
		if tt.ok {
			if err != nil {
				t.Errorf("origin %q: %v, want accepted", tt.origin, err)
				continue
			}
			ws.Close()
		} else if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
			t.Errorf("origin %q: err=%v resp=%v, want 403", tt.origin, err, resp)
		}
	}
}

// TestOriginAllowed checks the origin rules on their own.
//
// Example:
//
//	("https://app.example.com", pattern "*.example.com") → true
func TestOriginAllowed(t *testing.T) {
	allowed := []string{"localhost:3000", "*.example.com"}
	tests := []struct {
		origin, host string
		want         bool
	}{
		{"", "localhost:7778", true},
		{"http://localhost:7778", "localhost:7778", true}, // same site
		{"http://LOCALHOST:3000", "localhost:7778", true}, // case doesn't matter
		{"https://app.example.com", "localhost:7778", true},
		{"https://example.com", "localhost:7778", false},
		{"https://evil.test", "localhost:7778", false},
		{"not a url", "localhost:7778", false},
		{"null", "localhost:7778", false}, // sandboxed iframe / file://
	}
	for _, tt := range tests {
		if got := originAllowed(tt.origin, tt.host, allowed); got != tt.want {
			t.Errorf("originAllowed(%q, %q) = %v, want %v", tt.origin, tt.host, got, tt.want)
		}
	}
}

// TestWSServerFull checks MaxConns counts WebSocket and TCP clients
// together, and a refused browser is told why.
//
// Example:
//
//	MaxConns 1, a TCP client connected → ws client gets error{server_full}
func TestWSServerFull(t *testing.T) {
	cfg := testConfig()
	cfg.MaxConns = 1
	ts := startServer(t, cfg)
	a := dial(t, ts.addr)
	a.hello("ann")

	c := dialWS(t, ts.wsURL)
	c.expectError(protocol.CodeServerFull)
	c.expectClosed()
}

// TestWSShutdown checks WebSocket players are told about a shutdown too,
// before their connection closes.
//
// Example:
//
//	ann waiting over WebSocket; server stops → game_over{shutdown}, closed
func TestWSShutdown(t *testing.T) {
	ts := startServer(t, testConfig())
	c := dialWS(t, ts.wsURL)
	c.hello("ann")
	c.expect(protocol.TypeWaiting)

	if err := ts.stop(); err != nil {
		t.Fatalf("Serve returned %v", err)
	}
	expectShutdown(t, c)
}

// TestWSConnReadSplitsMessages checks the adapter's Read: every message
// is followed by exactly one "\n", even when read in tiny pieces.
//
// Example:
//
//	messages "ab", "c" read 1 byte at a time → "a" "b" "\n" "c" "\n"
func TestWSConnReadSplitsMessages(t *testing.T) {
	// A tiny WebSocket server: upgrade, send two messages, close.
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		ws.WriteMessage(websocket.TextMessage, []byte("ab"))
		ws.WriteMessage(websocket.TextMessage, []byte("c"))
		ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
		ws.Close()
	})}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ln)
	defer srv.Close()

	ws, _, err := websocket.DefaultDialer.Dial("ws://"+ln.Addr().String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	c := newWSConn(ws)
	defer c.Close()

	var got []string
	buf := make([]byte, 1)
	for {
		n, err := c.Read(buf)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		got = append(got, string(buf[:n]))
	}
	if want := "a b \n c \n"; strings.Join(got, " ") != want {
		t.Fatalf("pieces = %q, want %q", strings.Join(got, " "), want)
	}
}
