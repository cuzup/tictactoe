package server

import (
	"net"
	"sync"

	"github.com/cuzup/tiktactoe/internal/protocol"
)

// Channel sizes. in is small because a well-behaved client sends at most a
// message or two at a time; out is bigger because the server may send a
// few messages in a row (state + game_over + ...).
const (
	inCap  = 8
	outCap = 16
)

// Player wraps one client connection. Two goroutines own the socket:
// readLoop turns incoming lines into messages on In(), writeLoop sends
// whatever is passed to Send(). Nothing else in the server touches the
// socket directly.
type Player struct {
	ID   uint64
	Name string

	conn net.Conn
	in   chan protocol.Msg // client → server
	out  chan protocol.Msg // server → client
	done chan struct{}     // closed once when the player is finished

	closeOnce sync.Once
	closeErr  error // why the player was closed; read it only after Done()

	loops sync.WaitGroup // readLoop + writeLoop
}

// newPlayer wraps conn. Call start() to begin reading and writing.
//
// Example:
//
//	p := newPlayer(1, conn)
//	p.start()
//	defer p.Close(nil)
func newPlayer(id uint64, conn net.Conn) *Player {
	return &Player{
		ID:   id,
		conn: conn,
		in:   make(chan protocol.Msg, inCap),
		out:  make(chan protocol.Msg, outCap),
		done: make(chan struct{}),
	}
}

// start launches the two goroutines that own the socket.
//
// Example:
//
//	p.start() // from now on, messages arrive on p.In()
func (p *Player) start() {
	p.loops.Add(2)
	go p.readLoop()
	go p.writeLoop()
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

// Err says why the player was closed. Only meaningful after Done() is
// closed.
//
// Example:
//
//	<-p.Done()
//	p.Err() // io.EOF if the client hung up
func (p *Player) Err() error {
	<-p.done
	return p.closeErr
}

// Send queues a message for the client. It returns false if the player is
// already closed. done is checked first on its own because when several
// select cases are ready Go picks one at random: a closed player with room
// in out would otherwise "accept" the message sometimes.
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
	case <-p.done:
		return false
	}
}

// Close shuts the player down and records why. It's safe to call many
// times from many goroutines: sync.Once makes sure only the first call
// does anything, so close(done) never panics with "close of closed
// channel".
//
// Example:
//
//	p.Close(errors.New("bye"))
//	p.Close(nil) // no-op, p.Err() is still "bye"
func (p *Player) Close(reason error) {
	p.closeOnce.Do(func() {
		p.closeErr = reason
		close(p.done)
		p.conn.Close() // unblocks readLoop's Decode and writeLoop's Encode
	})
}

// wait blocks until both loops have exited.
//
// Example:
//
//	p.Close(nil)
//	p.wait() // readLoop and writeLoop are gone
func (p *Player) wait() { p.loops.Wait() }

// readLoop decodes messages from the socket and hands them to In(). Any
// read error (including the client hanging up) closes the player. It never
// closes in: a goroutine might still be reading it, and done is the "gone"
// signal instead.
//
// Example:
//
//	client writes {"type":"move","cell":4}\n → <-p.In() gives that Msg
func (p *Player) readLoop() {
	defer p.loops.Done()
	dec := protocol.NewDecoder(p.conn)
	for {
		m, err := dec.Decode()
		if err != nil {
			p.Close(err)
			return
		}
		select {
		case p.in <- m:
		case <-p.done:
			return
		}
	}
}

// writeLoop sends queued messages to the socket until the player closes.
// A write error closes the player.
//
// Example:
//
//	p.Send(NewWaiting()) → client reads {"type":"waiting"}\n
func (p *Player) writeLoop() {
	defer p.loops.Done()
	enc := protocol.NewEncoder(p.conn)
	for {
		select {
		case m := <-p.out:
			if err := enc.Encode(m); err != nil {
				p.Close(err)
				return
			}
		case <-p.done:
			return
		}
	}
}
