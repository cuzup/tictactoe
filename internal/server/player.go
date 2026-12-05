package server

import (
	"errors"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cuzup/tiktactoe/internal/protocol"
)

// Channel sizes. in is small because a well-behaved client sends at most a
// message or two at a time; out is bigger because the server may send a
// few messages in a row (state + game_over + ...).
const (
	inCap  = 8
	outCap = 16
)

// Reasons a Player gets closed by the server itself.
var (
	errSlow  = errors.New("client too slow: send buffer full")
	errFlood = errors.New("client flooding: receive buffer full")
)

// Player wraps one client connection. Two goroutines own the socket:
// readLoop turns incoming lines into messages on In(), writeLoop sends
// whatever is passed to Send(). Nothing else in the server touches the
// socket directly.
//
// Neither direction can block the rest of the server: a client that
// doesn't read (out fills up) or sends too fast (in fills up) is
// disconnected instead.
type Player struct {
	ID   uint64
	Name string

	cfg  Config
	log  *slog.Logger
	conn net.Conn
	in   chan protocol.Msg // client → server
	out  chan protocol.Msg // server → client
	done chan struct{}     // closed once when the player is finished

	closeOnce sync.Once
	closeErr  error // why the player was closed; read it only after Done()

	mu      sync.Mutex
	onClose func(*Player) // guarded by mu; set by the matchmaker while queued

	running atomic.Int32  // loops still running (2 → 0)
	exited  chan struct{} // closed when both loops have returned
	onExit  func()        // optional; runs once after both loops return
}

// newPlayer wraps conn. Call start() to begin reading and writing. Every
// message in and out is logged at debug level.
//
// Example:
//
//	p := newPlayer(1, conn, DefaultConfig(), slog.Default())
//	p.start()
//	defer p.Close(nil)
func newPlayer(id uint64, conn net.Conn, cfg Config, log *slog.Logger) *Player {
	return &Player{
		ID:     id,
		cfg:    cfg,
		log:    log.With("player", id),
		conn:   conn,
		in:     make(chan protocol.Msg, inCap),
		out:    make(chan protocol.Msg, outCap),
		done:   make(chan struct{}),
		exited: make(chan struct{}),
	}
}

// start launches the two goroutines that own the socket. Set onExit
// before calling it.
//
// Example:
//
//	p.onExit = func() { log.Println("player gone") }
//	p.start() // from now on, messages arrive on p.In()
func (p *Player) start() {
	p.running.Store(2)
	go p.readLoop()
	go p.writeLoop()
}

// loopExited is called by each loop as it returns. The last one out
// closes exited and runs onExit, so no extra goroutine is needed just to
// wait for the other two.
//
// Example:
//
//	readLoop returns  → running 2 → 1, nothing else
//	writeLoop returns → running 1 → 0, close(exited), onExit()
func (p *Player) loopExited() {
	if p.running.Add(-1) == 0 {
		close(p.exited)
		if p.onExit != nil {
			p.onExit()
		}
	}
}

// In is where the client's messages arrive. It is never closed: watch
// Done() to know when no more will come.
//
// Example:
//
//	select {
//	case m := <-p.In():  // got a message
//	case <-p.Done():     // player is gone
//	}
func (p *Player) In() <-chan protocol.Msg { return p.in }

// Done is closed when the player is finished for any reason (disconnect,
// error, Close). Closing a channel wakes every goroutine waiting on it, so
// it works as a broadcast "this player is gone" signal.
//
// Example:
//
//	<-p.Done() // blocks until the player is closed
func (p *Player) Done() <-chan struct{} { return p.done }

// Err says why the player was closed. It waits for Done() first.
//
// Example:
//
//	<-p.Done()
//	p.Err() // io.EOF if the client hung up
func (p *Player) Err() error {
	<-p.done
	return p.closeErr
}

// Send queues a message for the client and never blocks:
//   - out has room       → queued, returns true
//   - player is closed   → returns false
//   - out is full        → the client isn't reading fast enough; it's
//     closed with errSlow and Send returns false.
//
// done is checked first on its own because when several select cases are
// ready Go picks one at random: a closed player with room in out would
// otherwise "accept" the message sometimes.
//
// Example:
//
//	p.Send(protocol.NewWaiting()) // true: queued for writeLoop
func (p *Player) Send(m protocol.Msg) bool {
	select {
	case <-p.done:
		return false
	default:
	}
	select {
	case p.out <- m:
		return true
	default:
		p.Close(errSlow)
		return false
	}
}

// Close shuts the player down and records why. It's safe to call many
// times from many goroutines: sync.Once makes sure only the first call
// does anything, so close(done) never panics.
//
// It doesn't close the socket itself. It wakes readLoop (by moving its
// read deadline to now) and lets writeLoop send whatever is still queued,
// like a final game_over, before writeLoop closes the socket.
//
// The first call also runs the onClose hook, if one is set. The hook runs
// after the Once has finished, so if it blocks, other Close calls still
// return straight away instead of waiting on it.
//
// Example:
//
//	p.Send(protocol.NewError(code, "bye"))
//	p.Close(errors.New("bye")) // the error message still reaches the client
func (p *Player) Close(reason error) {
	first := false
	p.closeOnce.Do(func() {
		first = true
		p.closeErr = reason
		close(p.done)
		_ = p.conn.SetReadDeadline(time.Now())
	})
	if !first {
		return
	}
	p.mu.Lock()
	hook := p.onClose
	p.onClose = nil
	p.mu.Unlock()
	if hook != nil {
		hook(p)
	}
}

// setOnClose sets (or with nil, clears) the function Close will call. The
// matchmaker uses it to hear about players who leave while queued.
//
// Example:
//
//	p.setOnClose(func(p *Player) { leave <- p })
//	p.setOnClose(nil) // paired: stop telling the matchmaker
func (p *Player) setOnClose(fn func(*Player)) {
	p.mu.Lock()
	p.onClose = fn
	p.mu.Unlock()
}

// alive reports whether the player is still open, without blocking.
//
// Example:
//
//	p.alive() // true
//	p.Close(nil)
//	p.alive() // false
func (p *Player) alive() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

// wait blocks until both loops have exited and the socket is closed.
//
// Example:
//
//	p.Close(nil)
//	p.wait() // readLoop and writeLoop are gone
func (p *Player) wait() { <-p.exited }

// readLoop decodes messages from the socket and hands them to In().
//   - Each read must arrive within IdleTimeout, so a vanished client is
//     noticed.
//   - A bad line (not JSON, too long) gets a best-effort error reply, then
//     the player is closed.
//   - If nobody has taken the previous inCap messages, the client is
//     flooding and gets closed.
//
// It never closes in: another goroutine might be reading it, and done is
// the "gone" signal instead.
//
// Example:
//
//	client writes {"type":"move","cell":4}\n → <-p.In() gives that Msg
//	client writes "hello\n"                  → error{bad_message}, closed
func (p *Player) readLoop() {
	defer p.loopExited()
	dec := protocol.NewDecoder(p.conn)
	for {
		_ = p.conn.SetReadDeadline(time.Now().Add(p.cfg.IdleTimeout))
		// Close may have run just before the line above pushed the
		// deadline back out; check so we don't sleep for IdleTimeout.
		select {
		case <-p.done:
			return
		default:
		}

		m, err := dec.Decode()
		if err != nil {
			p.log.Debug("read failed", "err", err)
			if errors.Is(err, protocol.ErrBadJSON) || errors.Is(err, protocol.ErrLineTooLong) {
				p.Send(protocol.NewError(protocol.CodeBadMessage, err.Error()))
			}
			p.Close(err)
			return
		}
		p.log.Debug("recv", "type", m.Type)

		select {
		case p.in <- m:
		case <-p.done:
			return
		default:
			p.Send(protocol.NewError(protocol.CodeBadMessage, "too many messages"))
			p.Close(errFlood)
			return
		}
	}
}

// writeLoop sends queued messages until the player closes, giving each
// write WriteTimeout to finish. After Close it drains what's still in out
// (all within one WriteTimeout), then closes the socket.
//
// Example:
//
//	p.Send(gameOver); p.Close(nil) → client still receives game_over, then EOF
func (p *Player) writeLoop() {
	defer p.loopExited()
	defer p.conn.Close()

	enc := protocol.NewEncoder(p.conn)
	for {
		select {
		case m := <-p.out:
			p.log.Debug("send", "type", m.Type)
			_ = p.conn.SetWriteDeadline(time.Now().Add(p.cfg.WriteTimeout))
			if err := enc.Encode(m); err != nil {
				p.Close(err)
				return
			}
		case <-p.done:
			p.drain(enc)
			return
		}
	}
}

// drain writes whatever is left in out, stopping at the first error or
// when WriteTimeout runs out.
//
// Example:
//
//	out holds [state, game_over] when Close is called → both are written
func (p *Player) drain(enc *protocol.Encoder) {
	_ = p.conn.SetWriteDeadline(time.Now().Add(p.cfg.WriteTimeout))
	for {
		select {
		case m := <-p.out:
			if err := enc.Encode(m); err != nil {
				return
			}
		default:
			return
		}
	}
}
