package server

import (
	"context"
	"errors"

	"github.com/cuzup/tiktactoe/internal/game"
	"github.com/cuzup/tiktactoe/internal/protocol"
)

// errSessionOver is the close reason for players whose game has ended.
var errSessionOver = errors.New("session over")

// session is one game between two players. Its goroutine is the only one
// that touches the game.Game, so the board needs no lock: moves arrive as
// messages and are applied one at a time.
type session struct {
	srv     *Server
	id      uint64
	players [2]*Player // [0] plays X, [1] plays O
	g       game.Game
	over    bool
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
	}
	ss.run(ctx)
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
// is, apply their move, tell both players, until the game ends.
//
// Example (what each client sees):
//
//	match_start{you, opponent}
//	state{board: ".........", turn: "X"}
//	... state after every move ...
//	game_over{result, reason, board}
func (ss *session) run(ctx context.Context) {
	x, o := ss.players[0], ss.players[1]
	x.Send(protocol.NewMatchStart(ss.id, "X", o.Name))
	o.Send(protocol.NewMatchStart(ss.id, "O", x.Name))
	ss.broadcastState(nil)

	for !ss.over {
		cur := ss.player(ss.g.Turn)
		select {
		case m := <-cur.In():
			ss.fromCurrent(m)
		case <-ctx.Done():
			ss.over = true
		}
	}

	x.Close(errSessionOver)
	o.Close(errSessionOver)
}

// fromCurrent handles a message from the player whose turn it is.
//
// Example:
//
//	X sends move{cell:4} → board "....X....", both get state{turn:"O", last_move:4}
func (ss *session) fromCurrent(m protocol.Msg) {
	if m.Type != protocol.TypeMove || m.Cell == nil {
		return // handled properly in the next step
	}
	cell := *m.Cell
	if err := ss.g.Move(ss.g.Turn, cell); err != nil {
		return // handled properly in the next step
	}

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
