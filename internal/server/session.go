package server

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/cuzup/tiktactoe/internal/game"
	"github.com/cuzup/tiktactoe/internal/protocol"
)

// Close reasons used by sessions.
var (
	errQuit            = errors.New("client quit")
	errPostGameTimeout = errors.New("no requeue or quit after the game")
)

// session is one game between two players. Its goroutine is the only one
// that touches the game.Game, so the board needs no lock: moves arrive as
// messages and are applied one at a time.
type session struct {
	srv     *Server
	id      uint64
	players [2]*Player // [0] plays X, [1] plays O
	g       game.Game
	timer   *time.Timer // fires if the current player takes too long
	over    bool
	stopped bool // the server is shutting down

	started time.Time
	winner  game.Mark       // Empty for a draw or no result
	reason  protocol.Reason // why it ended
}

// runSession plays one game between x and o, start to finish.
//
// Example:
//
//	s.runSession(ctx, ann, bob) // returns when the game is over
func (s *Server) runSession(ctx context.Context, x, o *Player) {
	ss := &session{
		srv:     s,
		id:      s.nextGame.Add(1),
		players: [2]*Player{x, o},
		g:       game.New(),
		started: time.Now(),
	}
	ss.run(ctx)
	ss.logResult()
}

// logResult writes the one summary line for a finished game.
//
// Example log line:
//
//	level=INFO msg="game over" game=3 x=ann o=bob winner=X reason=line moves=5 duration=4.2s
func (ss *session) logResult() {
	winner := "none"
	if ss.winner != game.Empty {
		winner = ss.winner.String()
	}
	ss.srv.log.Info("game over",
		"game", ss.id,
		"x", ss.players[0].Name,
		"o", ss.players[1].Name,
		"winner", winner,
		"reason", ss.reason,
		"moves", ss.g.Moves,
		"duration", time.Since(ss.started).Round(time.Millisecond),
	)
}

// player returns who plays mark m.
//
// Example:
//
//	ss.player(game.X) // players[0]
//	ss.player(game.O) // players[1]
func (ss *session) player(m game.Mark) *Player {
	return ss.players[m-1] // X is 1, O is 2
}

// run announces the match, then loops: wait for the player whose turn it
// is, apply their move, tell both players, until the game ends. Then each
// player still connected is handed to its own post-game waiter.
//
// Example (what each client sees):
//
//	match_start{you, opponent}
//	state{board: ".........", turn: "X"}
//	... state after every move ...
//	game_over{result, reason, board}
func (ss *session) run(ctx context.Context) {
	x, o := ss.players[0], ss.players[1]
	turn := ss.srv.cfg.TurnTimeout
	x.Send(protocol.NewMatchStart(ss.id, "X", o.Name, turn))
	o.Send(protocol.NewMatchStart(ss.id, "O", x.Name, turn))
	ss.broadcastState(nil)

	ss.timer = time.NewTimer(ss.srv.cfg.TurnTimeout)
	defer ss.timer.Stop()

	for !ss.over {
		cur, oth := ss.player(ss.g.Turn), ss.player(ss.g.Turn.Other())
		select {
		case m := <-cur.In():
			ss.fromCurrent(cur, m)
		case m := <-oth.In():
			// Read the other player too, so a move out of turn gets an
			// answer right away instead of sitting in the buffer.
			ss.fromOther(oth, m)
		case <-cur.Done():
			ss.forfeit(cur)
		case <-oth.Done():
			ss.forfeit(oth)
		case <-ss.timer.C:
			ss.finish(ss.g.Turn.Other(), protocol.ReasonTimeout)
		case <-ctx.Done():
			ss.over = true
			ss.stopped = true
			ss.reason = protocol.ReasonShutdown
		}
	}

	if ss.stopped {
		board := ss.g.Board.String()
		sendShutdown(x, board)
		sendShutdown(o, board)
		return
	}
	// Hand-off: from here on this goroutine never reads x.In() or o.In()
	// again; each waiter becomes the only reader of its player.
	for _, p := range ss.players {
		if p.alive() {
			ss.srv.sessions.Add(1)
			go func() {
				defer ss.srv.sessions.Done()
				ss.srv.awaitRequeue(ctx, p)
			}()
		}
	}
}

// fromCurrent handles a message from the player whose turn it is. A bad
// move gets an error and the same player keeps the turn. Only a valid move
// restarts the turn timer, so sending junk can't stall the game forever.
//
// Example:
//
//	X sends move{cell:4} → board "....X....", both get state{turn:"O", last_move:4}
//	X sends move{cell:4} again later → X gets error{cell_taken}, still X's turn
//	X sends move{}       → X gets error{bad_message}
func (ss *session) fromCurrent(cur *Player, m protocol.Msg) {
	if m.Type == protocol.TypeQuit {
		cur.Close(errQuit)
		ss.forfeit(cur)
		return
	}
	if m.Type != protocol.TypeMove {
		cur.Send(unexpected(m))
		return
	}
	if m.Cell == nil {
		cur.Send(protocol.NewError(protocol.CodeBadMessage, "move needs a cell (0-8)"))
		return
	}
	cell := *m.Cell
	if err := ss.g.Move(ss.g.Turn, cell); err != nil {
		cur.Send(protocol.NewError(moveErrorCode(err), fmt.Sprintf("cell %d: %v", cell, err)))
		return
	}

	// Since Go 1.23, Reset on a running or fired timer is safe: no old
	// tick can be left in timer.C, so no Stop-and-drain dance is needed.
	ss.timer.Reset(ss.srv.cfg.TurnTimeout)

	switch ss.g.Status {
	case game.XWon:
		ss.finish(game.X, protocol.ReasonLine)
	case game.OWon:
		ss.finish(game.O, protocol.ReasonLine)
	case game.Draw:
		ss.finish(game.Empty, protocol.ReasonDraw)
	default:
		ss.broadcastState(&cell)
	}
}

// fromOther handles a message from the player who is waiting for the
// opponent to move.
//
// Example:
//
//	O sends move{cell:0} on X's turn → O gets error{not_your_turn}
//	O sends quit on X's turn         → O loses, X wins by opponent_left
func (ss *session) fromOther(oth *Player, m protocol.Msg) {
	if m.Type == protocol.TypeQuit {
		oth.Close(errQuit)
		ss.forfeit(oth)
		return
	}
	if m.Type == protocol.TypeMove {
		oth.Send(protocol.NewError(protocol.CodeNotYourTurn, "wait for your opponent to move"))
		return
	}
	oth.Send(unexpected(m))
}

// unexpected builds the error for a message that makes no sense during a
// game (hello, requeue, an unknown type...).
//
// Example:
//
//	unexpected(Msg{Type: "dance"}) // error{bad_message, `"dance" not allowed during a game`}
func unexpected(m protocol.Msg) protocol.Msg {
	return protocol.NewError(protocol.CodeBadMessage, fmt.Sprintf("%q not allowed during a game", m.Type))
}

// moveErrorCode turns a game rule error into the protocol error code the
// client sees.
//
// Example:
//
//	moveErrorCode(game.ErrOccupied)   // cell_taken
//	moveErrorCode(game.ErrOutOfRange) // bad_cell
func moveErrorCode(err error) protocol.Code {
	switch {
	case errors.Is(err, game.ErrOccupied):
		return protocol.CodeCellTaken
	case errors.Is(err, game.ErrOutOfRange):
		return protocol.CodeBadCell
	case errors.Is(err, game.ErrNotYourTurn):
		return protocol.CodeNotYourTurn
	case errors.Is(err, game.ErrGameOver):
		return protocol.CodeGameOver
	default:
		return protocol.CodeBadMessage
	}
}

// forfeit ends the game because leaver disconnected or quit: the other
// player wins. Sending to the leaver just fails quietly, since it's closed.
// If both leave at once, the first one noticed decides; nobody is left to
// tell, and the session still ends.
//
// Example:
//
//	O's connection drops → X gets game_over{result:"win", reason:"opponent_left"}
func (ss *session) forfeit(leaver *Player) {
	winner := game.X
	if leaver == ss.player(game.X) {
		winner = game.O
	}
	ss.finish(winner, protocol.ReasonOpponentLeft)
}

// broadcastState sends the board and whose turn it is to both players.
// lastMove is nil before the first move.
//
// Example:
//
//	ss.broadcastState(protocol.IntPtr(4)) // state{board:"....X....", turn:"O", last_move:4}
func (ss *session) broadcastState(lastMove *int) {
	m := protocol.NewState(ss.g.Board.String(), ss.g.Turn.String(), lastMove)
	for _, p := range ss.players {
		p.Send(m)
	}
}

// finish ends the game and tells each player their own result. winner is
// Empty for a draw.
//
// Example:
//
//	ss.finish(game.X, protocol.ReasonLine)
//	// X gets game_over{result:"win",  reason:"line", board}
//	// O gets game_over{result:"lose", reason:"line", board}
func (ss *session) finish(winner game.Mark, reason protocol.Reason) {
	ss.over = true
	ss.winner, ss.reason = winner, reason
	board := ss.g.Board.String()
	for _, mark := range []game.Mark{game.X, game.O} {
		ss.player(mark).Send(protocol.NewGameOver(resultFor(mark, winner), reason, board))
	}
}

// resultFor gives the result of the game from mark's point of view.
//
// Example:
//
//	resultFor(game.X, game.X)     // win
//	resultFor(game.O, game.X)     // lose
//	resultFor(game.X, game.Empty) // draw
func resultFor(mark, winner game.Mark) protocol.Result {
	switch winner {
	case game.Empty:
		return protocol.ResultDraw
	case mark:
		return protocol.ResultWin
	default:
		return protocol.ResultLose
	}
}

// awaitRequeue owns a player after a game ends, until it decides to play
// again or leave:
//   - requeue            → back to the matchmaker for a new opponent
//   - quit               → closed
//   - a move             → error{game_over}, keep waiting
//   - anything else      → error{bad_message}, keep waiting
//   - PostGameTimeout    → closed
//   - server stopping    → game_over{shutdown}, closed
//
// Example:
//
//	game_over arrives, client sends requeue → client gets waiting (or match_start)
func (s *Server) awaitRequeue(ctx context.Context, p *Player) {
	timer := time.NewTimer(s.cfg.PostGameTimeout)
	defer timer.Stop()
	for {
		select {
		case m := <-p.In():
			switch m.Type {
			case protocol.TypeRequeue:
				if !s.mm.Join(p) {
					sendShutdown(p, "")
				}
				return
			case protocol.TypeQuit:
				p.Close(errQuit)
				return
			case protocol.TypeMove:
				p.Send(protocol.NewError(protocol.CodeGameOver, "the game is over: send requeue or quit"))
			default:
				p.Send(protocol.NewError(protocol.CodeBadMessage, fmt.Sprintf("%q not allowed after a game: send requeue or quit", m.Type)))
			}
		case <-timer.C:
			p.Close(errPostGameTimeout)
			return
		case <-p.Done():
			return
		case <-ctx.Done():
			sendShutdown(p, "")
			return
		}
	}
}
