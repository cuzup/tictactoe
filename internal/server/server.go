package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/gorilla/websocket"

	"github.com/cuzup/tiktactoe/internal/protocol"
)

// maxNameLen is the longest player name kept (in characters); longer names
// are cut.
const maxNameLen = 32

// Accept retry delays: start small, double after each failure, cap at max.
const (
	minAcceptBackoff = 5 * time.Millisecond
	maxAcceptBackoff = time.Second
)

// Shutdown errors.
var (
	// errShutdown is the close reason for players dropped because the
	// server is stopping.
	errShutdown = errors.New("server shutting down")

	// ErrGraceExceeded is returned by Serve when some connections didn't
	// finish within ShutdownGrace and had to be force-closed.
	ErrGraceExceeded = errors.New("shutdown grace period exceeded")
)

// Server accepts connections, runs the handshake for each one, and hands
// players to the matchmaker, which starts a session for every pair.
type Server struct {
	cfg      Config
	log      *slog.Logger
	mm       *Matchmaker
	upgrader websocket.Upgrader // turns /ws requests into WebSocket connections

	nextID   atomic.Uint64 // player IDs: 1, 2, 3, ...
	nextGame atomic.Uint64 // game IDs: 1, 2, 3, ...

	connected   atomic.Int64 // live connections (counted against MaxConns)
	gamesActive atomic.Int64 // games being played right now
	gamesTotal  atomic.Int64 // games started since the server began

	conns    sync.WaitGroup // connection goroutines still running
	sessions sync.WaitGroup // session goroutines still running

	mu      sync.Mutex
	players map[uint64]*Player // every live connection, for force-closing
}

// New creates a server. Zero settings in cfg get their defaults.
//
// Example:
//
//	srv := New(DefaultConfig(), slog.Default())
//	srv.ListenAndServe(ctx)
func New(cfg Config, log *slog.Logger) *Server {
	s := &Server{
		cfg:     cfg.withDefaults(),
		log:     log,
		players: make(map[uint64]*Player),
	}
	s.mm = newMatchmaker(s.startSession)
	s.upgrader = newUpgrader(s.cfg)
	return s
}

// ListenAndServe opens the TCP listener on cfg.Addr and, unless
// cfg.WSAddr is empty, the WebSocket listener on cfg.WSAddr, then serves
// both until ctx is cancelled. Both ports are opened before serving starts,
// so a port already in use is reported straight away.
//
// Example:
//
//	err := srv.ListenAndServe(ctx) // blocks until ctx is done
func (s *Server) ListenAndServe(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.Addr)
	if err != nil {
		return err
	}
	if s.cfg.WSAddr == "" {
		return s.Serve(ctx, ln)
	}
	wsLn, err := net.Listen("tcp", s.cfg.WSAddr)
	if err != nil {
		ln.Close()
		return err
	}
	return s.ServeWithWS(ctx, ln, wsLn)
}

// Serve starts the matchmaker, then accepts connections from ln until ctx
// is cancelled, handling each one in its own goroutine. Cancelling ctx
// closes ln, which is what unblocks Accept.
//
// Shutdown then spreads through the same ctx: the matchmaker, every
// session and every handshake see ctx.Done(), tell their players
// game_over{shutdown} and close them. Serve waits for all of that, at most
// ShutdownGrace, and then force-closes whatever is left. Call it only once
// per Server.
//
// Example:
//
//	ln, _ := net.Listen("tcp", "127.0.0.1:0") // port 0: pick a free port
//	go srv.Serve(ctx, ln)
//	addr := ln.Addr().String()                // e.g. "127.0.0.1:43127"
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	return s.serve(ctx, ln, nil)
}

// ServeWithWS is Serve plus a WebSocket listener for browsers: wsLn
// answers GET /ws. Players from either listener meet in the same
// matchmaker and play each other.
//
// Example:
//
//	go srv.ServeWithWS(ctx, tcpLn, wsLn) // nc → tcpLn, browser → ws://.../ws
func (s *Server) ServeWithWS(ctx context.Context, ln, wsLn net.Listener) error {
	return s.serve(ctx, ln, wsLn)
}

// serve is the body of Serve and ServeWithWS. wsLn may be nil.
//
// Example:
//
//	s.serve(ctx, tcpLn, nil) // TCP only
func (s *Server) serve(ctx context.Context, ln, wsLn net.Listener) error {
	// Our own cancel, so everything also stops if Accept fails for real.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { ln.Close() })
	defer stop()
	s.log.Info("listening", "addr", ln.Addr().String(), "transport", "tcp")
	go s.mm.Run(ctx)

	wsDone := make(chan struct{})
	go func() {
		defer close(wsDone)
		if wsLn != nil {
			s.serveWS(ctx, wsLn)
		}
	}()

	statsDone := make(chan struct{})
	go func() {
		defer close(statsDone)
		s.logStats(ctx)
	}()
	defer func() { <-statsDone }()

	var err error
	var backoff time.Duration
	for {
		var conn net.Conn
		conn, err = ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				err = nil // we closed the listener ourselves: normal shutdown
				break
			}
			if errors.Is(err, net.ErrClosed) {
				break // someone else closed it: give up and report it
			}
			// Probably temporary (e.g. too many open files): wait, retry.
			backoff = nextBackoff(backoff)
			s.log.Warn("accept failed, retrying", "err", err, "retry_in", backoff)
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
			}
			continue
		}
		backoff = 0

		s.conns.Add(1)
		go s.serveConn(ctx, conn)
	}

	s.log.Info("shutting down")
	cancel()
	<-wsDone // no WebSocket handler can add a connection after this
	if werr := s.waitAll(); werr != nil && err == nil {
		err = werr
	}
	s.log.Info("stopped")
	return err
}

// waitAll waits for the matchmaker, sessions and connections to finish.
// sync.WaitGroup has no timeout, so the waiting happens in a goroutine
// that closes a channel, and we select on that channel or a timer.
//
// Example:
//
//	everything finishes in 20ms          → nil
//	a client still stuck after the grace → force-close, ErrGraceExceeded
func (s *Server) waitAll() error {
	all := make(chan struct{})
	go func() {
		<-s.mm.stopped    // no new sessions can start after this
		s.sessions.Wait() // sessions close their players on ctx.Done
		s.conns.Wait()    // every connection goroutine has returned
		close(all)
	}()

	grace := time.NewTimer(s.cfg.ShutdownGrace)
	defer grace.Stop()
	select {
	case <-all:
		return nil
	case <-grace.C:
		n := s.forceClose()
		s.log.Warn("shutdown grace exceeded, force-closed connections", "count", n)
		<-all
		return ErrGraceExceeded
	}
}

// forceClose closes every live socket at once, skipping the polite drain.
// It returns how many there were.
//
// Example:
//
//	s.forceClose() // 3: three clients were still connected
func (s *Server) forceClose() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.players {
		p.conn.Close()
	}
	return len(s.players)
}

// serveConn admits one new connection, from either transport: over
// MaxConns it's turned away with server_full, otherwise it's handled. The
// caller has already done s.conns.Add(1); serveConn does the Done.
//
// Example:
//
//	s.conns.Add(1)
//	go s.serveConn(ctx, conn) // TCP accept loop
func (s *Server) serveConn(ctx context.Context, conn net.Conn) {
	defer s.conns.Done()
	// Add first, then check: two connections arriving at once can't both
	// squeeze into the last free slot.
	if s.connected.Add(1) > int64(s.cfg.MaxConns) {
		s.connected.Add(-1)
		s.rejectFull(conn)
		return
	}
	s.handle(ctx, conn)
}

// handle runs one connection: wrap it in a Player, do the handshake, then
// hand the player to the matchmaker. From then on the matchmaker (and
// later a session) owns it, and handle returns.
//
// Example:
//
//	client: {"type":"hello","name":"ann","version":1}
//	server: {"type":"welcome","player_id":1}
func (s *Server) handle(ctx context.Context, conn net.Conn) {
	p := newPlayer(s.nextID.Add(1), conn, s.cfg, s.log)
	s.conns.Add(1)
	s.mu.Lock()
	s.players[p.ID] = p
	s.mu.Unlock()
	p.onExit = func() {
		s.mu.Lock()
		delete(s.players, p.ID)
		s.mu.Unlock()
		s.connected.Add(-1)
		s.log.Debug("disconnected", "player", p.ID, "remote", conn.RemoteAddr().String(), "reason", p.Err())
		s.conns.Done()
	}
	p.start()

	if !s.handshake(ctx, p) {
		return
	}
	s.log.Info("player joined", "player", p.ID, "name", p.Name)

	if !s.mm.Join(p) { // matchmaker already stopped: server is shutting down
		sendShutdown(p, "")
	}
}

// sendShutdown tells a player the server is stopping, then closes it.
// board is the final board if they were in a game, or "".
//
// Example:
//
//	sendShutdown(p, "X...O....") // game_over{reason:"shutdown", board}, then EOF
func sendShutdown(p *Player, board string) {
	p.Send(protocol.NewGameOver("", protocol.ReasonShutdown, board))
	p.Close(errShutdown)
}

// startSession is the matchmaker's "start" function: it picks X and O at
// random and runs the game in its own goroutine.
//
// Example:
//
//	s.startSession(ctx, ann, bob) // ann is X half the time, O the other half
func (s *Server) startSession(ctx context.Context, a, b *Player) {
	if rand.IntN(2) == 0 {
		a, b = b, a
	}
	s.sessions.Add(1)
	s.gamesActive.Add(1)
	s.gamesTotal.Add(1)
	go func() {
		defer s.sessions.Done()
		defer s.gamesActive.Add(-1)
		s.runSession(ctx, a, b)
	}()
}

// nextBackoff doubles the accept retry delay, starting at
// minAcceptBackoff and never going over maxAcceptBackoff.
//
// Example:
//
//	nextBackoff(0)           // 5ms
//	nextBackoff(5ms)         // 10ms
//	nextBackoff(800ms)       // 1s (capped)
func nextBackoff(d time.Duration) time.Duration {
	if d <= 0 {
		return minAcceptBackoff
	}
	return min(2*d, maxAcceptBackoff)
}

// rejectFull tells a client the server is at MaxConns and hangs up. It
// runs on the connection's own goroutine, so a slow client can't hold up
// Accept.
//
// Example:
//
//	MaxConns 2, third client connects → {"type":"error","code":"server_full",...}, EOF
func (s *Server) rejectFull(conn net.Conn) {
	defer conn.Close()
	s.log.Warn("server full, rejecting", "remote", conn.RemoteAddr().String(), "max_conns", s.cfg.MaxConns)
	_ = conn.SetWriteDeadline(time.Now().Add(s.cfg.WriteTimeout))
	_ = protocol.NewEncoder(conn).Encode(protocol.NewError(protocol.CodeServerFull, "server is full, try again later"))
}

// Stats is a snapshot of the server's counters.
type Stats struct {
	Connected   int64 // live connections
	Waiting     int64 // players queued for an opponent
	GamesActive int64 // games in progress
	GamesTotal  int64 // games started since the server began
}

// Stats reads the current counters. Safe from any goroutine.
//
// Example:
//
//	srv.Stats() // {Connected:3 Waiting:1 GamesActive:1 GamesTotal:4}
func (s *Server) Stats() Stats {
	return Stats{
		Connected:   s.connected.Load(),
		Waiting:     int64(s.mm.Waiting()),
		GamesActive: s.gamesActive.Load(),
		GamesTotal:  s.gamesTotal.Load(),
	}
}

// logStats logs the counters every StatsInterval until ctx is cancelled.
// It does nothing if StatsInterval is 0.
//
// Example log line:
//
//	level=INFO msg=stats connected=100 waiting=0 games_active=50 games_total=120
func (s *Server) logStats(ctx context.Context) {
	if s.cfg.StatsInterval <= 0 {
		return
	}
	ticker := time.NewTicker(s.cfg.StatsInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			st := s.Stats()
			s.log.Info("stats",
				"connected", st.Connected,
				"waiting", st.Waiting,
				"games_active", st.GamesActive,
				"games_total", st.GamesTotal,
			)
		case <-ctx.Done():
			return
		}
	}
}

// handshake waits for the client's first message, which must be a hello
// with the right protocol version, sent within HandshakeTimeout. On
// success it sets the player's name and replies welcome; otherwise it
// sends an error and closes the player.
//
// Example:
//
//	{"type":"hello","name":"ann","version":1} → welcome, true
//	{"type":"move","cell":4}                  → error{handshake_required}, false
//	{"type":"hello","version":2}              → error{bad_version}, false
//	(nothing for 10s)                         → error{handshake_required}, false
func (s *Server) handshake(ctx context.Context, p *Player) bool {
	timer := time.NewTimer(s.cfg.HandshakeTimeout)
	defer timer.Stop()

	select {
	case m := <-p.In():
		switch {
		case m.Type != protocol.TypeHello:
			reject(p, protocol.CodeHandshakeRequired, fmt.Sprintf("first message must be hello, got %q", m.Type))
			return false
		case m.Version != protocol.Version:
			reject(p, protocol.CodeBadVersion, fmt.Sprintf("protocol version %d not supported, use %d", m.Version, protocol.Version))
			return false
		}
		p.Name = cleanName(m.Name, p.ID)
		return p.Send(protocol.NewWelcome(p.ID))

	case <-timer.C:
		reject(p, protocol.CodeHandshakeRequired, fmt.Sprintf("no hello within %s", s.cfg.HandshakeTimeout))
		return false

	case <-p.Done():
		return false

	case <-ctx.Done():
		p.Close(errShutdown)
		return false
	}
}

// reject sends an error to the client and closes it. Thanks to the drain
// in writeLoop the error still arrives before the connection ends.
//
// Example:
//
//	reject(p, protocol.CodeBadVersion, "use 1") // client gets error, then EOF
func reject(p *Player, code protocol.Code, text string) {
	p.Send(protocol.NewError(code, text))
	p.Close(fmt.Errorf("%s: %s", code, text))
}

// cleanName makes a client-chosen name safe to show: control characters
// are removed, spaces at the ends trimmed, and the length capped at
// maxNameLen characters. An empty result becomes "player-<id>".
//
// Example:
//
//	cleanName("  ann  ", 1)    // "ann"
//	cleanName("a\x1b[31mb", 2) // "a[31mb" (escape char removed)
//	cleanName("", 7)           // "player-7"
func cleanName(name string, id uint64) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1 // drop it
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if r := []rune(name); len(r) > maxNameLen {
		name = string(r[:maxNameLen])
	}
	if name == "" {
		name = fmt.Sprintf("player-%d", id)
	}
	return name
}
