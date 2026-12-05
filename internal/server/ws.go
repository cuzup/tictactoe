package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cuzup/tiktactoe/internal/protocol"
)

// wsConn makes a WebSocket connection look like a plain net.Conn, so a
// browser becomes an ordinary Player: same handshake, matchmaker and
// session as a TCP client.
//
// Each WebSocket message is treated as one line: Read adds a "\n" after
// every incoming message, so clients don't have to (a trailing "\n" they
// do send just makes an empty line, which the decoder skips). Each Write
// becomes one outgoing text message.
type wsConn struct {
	ws      *websocket.Conn
	msg     io.Reader // the incoming message being read; nil between messages
	newline bool      // a "\n" is owed before the next message
}

// newWSConn wraps an upgraded WebSocket.
//
// Example:
//
//	ws, _ := upgrader.Upgrade(w, r, nil)
//	conn := newWSConn(ws) // use it like any net.Conn
func newWSConn(ws *websocket.Conn) *wsConn {
	return &wsConn{ws: ws}
}

// Read returns the bytes of incoming messages as one stream, with a "\n"
// after each message. A normal close from the peer reads as io.EOF.
//
// Example:
//
//	peer sends `{"type":"quit"}` → Read gives `{"type":"quit"}`, then "\n"
func (c *wsConn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if c.newline {
		c.newline = false
		p[0] = '\n'
		return 1, nil
	}
	for c.msg == nil {
		_, r, err := c.ws.NextReader()
		if err != nil {
			if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway, websocket.CloseNoStatusReceived) {
				return 0, io.EOF
			}
			return 0, err
		}
		c.msg = r
	}
	n, err := c.msg.Read(p)
	if errors.Is(err, io.EOF) { // end of this message
		c.msg = nil
		if n == 0 {
			p[0] = '\n'
			return 1, nil
		}
		c.newline = true
		return n, nil
	}
	return n, err
}

// Write sends p as one text message. The server's encoder writes one JSON
// line per call, so each message carries exactly one protocol message.
//
// Example:
//
//	c.Write([]byte(`{"type":"waiting"}` + "\n")) // one WebSocket message
func (c *wsConn) Write(p []byte) (int, error) {
	if err := c.ws.WriteMessage(websocket.TextMessage, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Close says goodbye with a normal close frame (best effort, at most one
// second) and closes the socket.
//
// Example:
//
//	c.Close() // the browser's onclose fires with code 1000
func (c *wsConn) Close() error {
	bye := websocket.FormatCloseMessage(websocket.CloseNormalClosure, "")
	_ = c.ws.WriteControl(websocket.CloseMessage, bye, time.Now().Add(time.Second))
	return c.ws.Close()
}

// LocalAddr is the server's end of the connection.
//
// Example:
//
//	c.LocalAddr().String() // "127.0.0.1:7778"
func (c *wsConn) LocalAddr() net.Addr { return c.ws.LocalAddr() }

// RemoteAddr is the browser's end of the connection.
//
// Example:
//
//	c.RemoteAddr().String() // "127.0.0.1:53114"
func (c *wsConn) RemoteAddr() net.Addr { return c.ws.RemoteAddr() }

// SetDeadline sets both the read and the write deadline.
//
// Example:
//
//	c.SetDeadline(time.Now().Add(5 * time.Second))
func (c *wsConn) SetDeadline(t time.Time) error {
	return errors.Join(c.SetReadDeadline(t), c.SetWriteDeadline(t))
}

// SetReadDeadline limits how long Read may wait. When it passes, reading
// is over for good, but writing still works: that's what lets a Player
// stop reading and still deliver its last messages.
//
// Example:
//
//	c.SetReadDeadline(time.Now()) // wakes a blocked Read with a timeout
func (c *wsConn) SetReadDeadline(t time.Time) error { return c.ws.SetReadDeadline(t) }

// SetWriteDeadline limits how long each Write may take.
//
// Example:
//
//	c.SetWriteDeadline(time.Now().Add(5 * time.Second))
func (c *wsConn) SetWriteDeadline(t time.Time) error { return c.ws.SetWriteDeadline(t) }

// newUpgrader builds the HTTP → WebSocket upgrader. Browsers send an
// Origin header; only the server's own origin and the allowed list may
// connect, so a random website can't open games in a visitor's browser.
//
// Example:
//
//	s.upgrader = newUpgrader(cfg) // cfg.WSOrigins "localhost:3000"
func newUpgrader(cfg Config) websocket.Upgrader {
	allowed := splitList(cfg.WSOrigins)
	return websocket.Upgrader{
		HandshakeTimeout: cfg.HandshakeTimeout,
		CheckOrigin: func(r *http.Request) bool {
			return originAllowed(r.Header.Get("Origin"), r.Host, allowed)
		},
	}
}

// originAllowed decides whether a WebSocket request may connect:
//   - no Origin header: not a browser (Go test, CLI) → allowed
//   - Origin host equals the server's host → allowed (same site)
//   - Origin host matches an allowed pattern ("localhost:3000",
//     "*.example.com") → allowed
//
// Example:
//
//	originAllowed("http://localhost:3000", "localhost:7778", []string{"localhost:3000"}) // true
//	originAllowed("https://evil.test", "localhost:7778", []string{"localhost:3000"})     // false
func originAllowed(origin, host string, allowed []string) bool {
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, host) {
		return true
	}
	for _, pattern := range allowed {
		if ok, _ := path.Match(strings.ToLower(pattern), strings.ToLower(u.Host)); ok {
			return true
		}
	}
	return false
}

// splitList turns "a, b,,c" into ["a" "b" "c"].
//
// Example:
//
//	splitList("localhost:3000, 127.0.0.1:3000") // ["localhost:3000" "127.0.0.1:3000"]
func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// serveWS runs the HTTP server for WebSocket clients on ln until ctx is
// cancelled, then stops it. It returns only once no request handler can
// start a new connection any more.
//
// Example:
//
//	go s.serveWS(ctx, wsLn) // browsers connect to ws://host:7778/ws
func (s *Server) serveWS(ctx context.Context, ln net.Listener) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws", func(w http.ResponseWriter, r *http.Request) {
		s.handleWS(ctx, w, r)
	})
	hs := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: s.cfg.HandshakeTimeout,
		ErrorLog:          slog.NewLogLogger(s.log.Handler(), slog.LevelWarn),
	}

	served := make(chan error, 1)
	go func() { served <- hs.Serve(ln) }()
	s.log.Info("listening", "addr", ln.Addr().String(), "transport", "websocket", "path", "/ws")

	select {
	case <-ctx.Done():
	case err := <-served:
		s.log.Error("websocket server stopped", "err", err)
		return
	}
	// Shutdown stops new requests and waits for handlers still before the
	// upgrade. Upgraded connections aren't its business: they are Players,
	// and the normal shutdown path closes them.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), s.cfg.ShutdownGrace)
	defer cancel()
	_ = hs.Shutdown(shutdownCtx)
	<-served
}

// handleWS upgrades one request to a WebSocket and serves it as a Player,
// exactly like a TCP connection.
//
// Example:
//
//	GET /ws (Upgrade: websocket) → 101 Switching Protocols, then the usual
//	hello → welcome → waiting → match_start ...
func (s *Server) handleWS(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	if ctx.Err() != nil {
		http.Error(w, "server is shutting down", http.StatusServiceUnavailable)
		return
	}
	// Count the connection before upgrading. Until the upgrade, the HTTP
	// server's Shutdown waits for this handler; after it, it doesn't. So
	// adding here guarantees the shutdown wait in Serve sees this conn.
	s.conns.Add(1)
	ws, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil { // Upgrade has already sent the HTTP error (e.g. 403)
		s.log.Debug("websocket upgrade failed", "remote", r.RemoteAddr, "origin", r.Header.Get("Origin"), "err", err)
		s.conns.Done()
		return
	}
	ws.SetReadLimit(protocol.MaxLineSize)
	s.serveConn(ctx, newWSConn(ws))
}
