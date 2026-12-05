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

	"github.com/cuzup/tiktactoe/internal/protocol"
)

// maxNameLen is the longest player name kept (in characters); longer names
// are cut.
const maxNameLen = 32

// errShutdown is the close reason for players dropped because the server
// is stopping.
var errShutdown = errors.New("server shutting down")

// Server accepts connections, runs the handshake for each one, and hands
// players to the matchmaker, which starts a session for every pair.
type Server struct {
	cfg Config
	log *slog.Logger
	mm  *Matchmaker

	nextID   atomic.Uint64 // player IDs: 1, 2, 3, ...
	nextGame atomic.Uint64 // game IDs: 1, 2, 3, ...

	gamesActive atomic.Int64 // games being played right now
	gamesTotal  atomic.Int64 // games started since the server began

	conns    sync.WaitGroup // connection goroutines still running
	sessions sync.WaitGroup // session goroutines still running
}

// New creates a server. Zero settings in cfg get their defaults.
//
// Example:
//
//	srv := New(DefaultConfig(), slog.Default())
//	srv.ListenAndServe(ctx)
func New(cfg Config, log *slog.Logger) *Server {
	s := &Server{cfg: cfg.withDefaults(), log: log}
	s.mm = newMatchmaker(s.startSession)
	return s
}

// ListenAndServe opens a TCP listener on cfg.Addr and serves it until ctx
// is cancelled.
//
// Example:
//
//	err := srv.ListenAndServe(ctx) // blocks until ctx is done
func (s *Server) ListenAndServe(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.Addr)
	if err != nil {
		return err
	}
	return s.Serve(ctx, ln)
}

// Serve starts the matchmaker, then accepts connections from ln until ctx
// is cancelled, handling each one in its own goroutine. Cancelling ctx
// closes ln, which is what unblocks Accept. Serve returns once the
// matchmaker, every session and every connection has finished. Call it
// only once per Server.
//
// Example:
//
//	ln, _ := net.Listen("tcp", "127.0.0.1:0") // port 0: pick a free port
//	go srv.Serve(ctx, ln)
//	addr := ln.Addr().String()                // e.g. "127.0.0.1:43127"
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	stop := context.AfterFunc(ctx, func() { ln.Close() })
	defer stop()
	s.log.Info("listening", "addr", ln.Addr().String())
	go s.mm.Run(ctx)

	var err error
	for {
		var conn net.Conn
		conn, err = ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				err = nil // we closed the listener ourselves: normal shutdown
			}
			break
		}
		s.conns.Add(1)
		go s.handle(ctx, conn)
	}

	<-s.mm.stopped    // no new sessions can start after this
	s.sessions.Wait() // sessions close their players on ctx.Done
	s.conns.Wait()    // every connection goroutine has returned
	s.log.Info("stopped")
	return err
}

// handle runs one connection: wrap it in a Player, do the handshake, then
// hand the player to the matchmaker. From then on the matchmaker (and
// later a session) owns it, and handle's goroutine ends.
//
// Example:
//
//	client: {"type":"hello","name":"ann","version":1}
//	server: {"type":"welcome","player_id":1}
func (s *Server) handle(ctx context.Context, conn net.Conn) {
	defer s.conns.Done()

	p := newPlayer(s.nextID.Add(1), conn, s.cfg, s.log)
	s.conns.Add(1)
	p.onExit = func() {
		s.log.Debug("disconnected", "player", p.ID, "remote", conn.RemoteAddr().String(), "reason", p.Err())
		s.conns.Done()
	}
	p.start()

	if !s.handshake(ctx, p) {
		return
	}
	s.log.Info("player joined", "player", p.ID, "name", p.Name)

	if !s.mm.Join(p) { // matchmaker already stopped: server is shutting down
		p.Send(protocol.NewGameOver("", protocol.ReasonShutdown, ""))
		p.Close(errShutdown)
	}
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
