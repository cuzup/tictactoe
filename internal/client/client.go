package client

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"time"

	"github.com/cuzup/tiktactoe/internal/game"
	"github.com/cuzup/tiktactoe/internal/protocol"
)

// Errors Play can return besides network errors. Compare with errors.Is.
var (
	ErrConnectionLost = errors.New("connection lost")
	ErrServerShutdown = errors.New("server shut down")
	ErrServerFull     = errors.New("server is full")
	ErrRejected       = errors.New("server rejected the client")
)

// Options configures one bot.
type Options struct {
	Addr   string        // server address, e.g. "localhost:7777"
	Name   string        // name shown to opponents
	Games  int           // games to play before quitting; 0 = until ctx is cancelled
	Delay  time.Duration // pause before each move, to make games watchable
	Random bool          // play random legal moves instead of the strategy
	Rand   *rand.Rand    // random source; nil = a fresh unseeded one
}

// Summary is what one bot did.
type Summary struct {
	Name                string
	Games               int // games finished with a result
	Wins, Losses, Draws int
	Timeouts, Forfeits  int // of those games, how many ended by timeout / opponent leaving
	MovesSent, BadMoves int // moves sent, and how many the server rejected
}

// String gives a one-line report.
//
// Example:
//
//	bot-3: 3 games, 1 win, 1 loss, 1 draw
func (s Summary) String() string {
	return fmt.Sprintf("%s: %d games, %d win, %d loss, %d draw", s.Name, s.Games, s.Wins, s.Losses, s.Draws)
}

// Play connects one bot to the server and plays until it has finished
// opts.Games games, then says quit. Between games it sends requeue to get
// a new opponent.
//
// It returns the summary so far plus:
//   - nil when all games were played,
//   - ctx.Err() if ctx was cancelled (it still sends quit first),
//   - ErrServerShutdown, ErrServerFull, ErrConnectionLost, ErrRejected,
//     or a dial error.
//
// Example:
//
//	sum, err := Play(ctx, Options{Addr: "localhost:7777", Name: "bot-1", Games: 3})
//	// sum.Games == 3, err == nil
func Play(ctx context.Context, opts Options) (Summary, error) {
	sum := Summary{Name: opts.Name}
	rnd := opts.Rand
	if rnd == nil {
		rnd = rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
	}

	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", opts.Addr)
	if err != nil {
		return sum, err
	}
	defer conn.Close()

	msgs := readMessages(conn)
	defer func() {
		conn.Close()
		for range msgs { // let the reader goroutine finish
		}
	}()

	enc := protocol.NewEncoder(conn)
	if err := enc.Encode(protocol.NewHello(opts.Name)); err != nil {
		return sum, err
	}

	var me game.Mark
	for {
		var m protocol.Msg
		var ok bool
		select {
		case m, ok = <-msgs:
			if !ok {
				return sum, ErrConnectionLost
			}
		case <-ctx.Done():
			_ = enc.Encode(protocol.NewQuit())
			return sum, ctx.Err()
		}

		switch m.Type {
		case protocol.TypeWelcome, protocol.TypeWaiting:
			// nothing to do: wait for match_start

		case protocol.TypeMatchStart:
			me, _ = game.ParseMark(m.You)

		case protocol.TypeState:
			if m.Turn != me.String() {
				continue
			}
			board, err := game.ParseBoard(m.Board)
			if err != nil {
				return sum, fmt.Errorf("bad board from server: %w", err)
			}
			if !sleep(ctx, opts.Delay) {
				continue // ctx cancelled: the next loop turn quits
			}
			cell := pickMove(board, me, opts.Random, rnd)
			sum.MovesSent++
			if err := enc.Encode(protocol.NewMove(cell)); err != nil {
				return sum, err
			}

		case protocol.TypeError:
			switch m.Code {
			case protocol.CodeServerFull:
				return sum, ErrServerFull
			case protocol.CodeBadVersion, protocol.CodeHandshakeRequired:
				return sum, fmt.Errorf("%w: %s", ErrRejected, m.Text)
			default: // a move the server didn't like; the next state retries
				sum.BadMoves++
			}

		case protocol.TypeGameOver:
			if m.Reason == protocol.ReasonShutdown {
				return sum, ErrServerShutdown
			}
			sum.record(m)
			if opts.Games > 0 && sum.Games >= opts.Games {
				return sum, enc.Encode(protocol.NewQuit())
			}
			if err := enc.Encode(protocol.NewRequeue()); err != nil {
				return sum, err
			}
		}
	}
}

// record adds one finished game to the summary.
//
// Example:
//
//	sum.record(game_over{result:"win", reason:"timeout"}) // Games+1, Wins+1, Timeouts+1
func (s *Summary) record(m protocol.Msg) {
	s.Games++
	switch m.Result {
	case protocol.ResultWin:
		s.Wins++
	case protocol.ResultLose:
		s.Losses++
	case protocol.ResultDraw:
		s.Draws++
	}
	switch m.Reason {
	case protocol.ReasonTimeout:
		s.Timeouts++
	case protocol.ReasonOpponentLeft:
		s.Forfeits++
	}
}

// pickMove chooses the bot's next cell: the strategy, or a random legal
// cell when random is true.
//
// Example:
//
//	pickMove(b, game.X, false, rnd) // same as ChooseMove(b, game.X, rnd)
//	pickMove(b, game.X, true, rnd)  // any free cell
func pickMove(b game.Board, me game.Mark, random bool, rnd *rand.Rand) int {
	if random {
		free := b.Free()
		return free[rnd.IntN(len(free))]
	}
	return ChooseMove(b, me, rnd)
}

// readMessages decodes messages from conn on its own goroutine and sends
// them on the returned channel, which is closed when the connection ends.
// This turns a blocking read into something Play can select on together
// with ctx.Done().
//
// Example:
//
//	for m := range readMessages(conn) { ... } // ends when conn closes
func readMessages(conn net.Conn) <-chan protocol.Msg {
	out := make(chan protocol.Msg, 16)
	go func() {
		defer close(out)
		dec := protocol.NewDecoder(conn)
		for {
			m, err := dec.Decode()
			if err != nil {
				return
			}
			out <- m
		}
	}()
	return out
}

// sleep waits for d, or until ctx is cancelled. It reports whether the
// full wait happened.
//
// Example:
//
//	sleep(ctx, 500*time.Millisecond) // true after 0.5s, false if ctx ends first
func sleep(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}
