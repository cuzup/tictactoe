package game

import (
	"errors"
	"fmt"
)

// Errors returned by Game.Move. They are sentinel values: compare with
// errors.Is, never with the message text. The server maps each one to a
// protocol error code (game_over, not_your_turn, bad_cell, cell_taken).
//
// Example:
//
//	if errors.Is(err, ErrOccupied) { /* tell the player "cell_taken" */ }
var (
	ErrGameOver    = errors.New("game: game is over")
	ErrNotYourTurn = errors.New("game: not your turn")
	ErrOutOfRange  = errors.New("game: cell out of range")
	ErrOccupied    = errors.New("game: cell already taken")
)

// Status says whether a game is still running and, if not, how it ended.
type Status uint8

// InProgress must stay first (= 0) so a zero-value Game is still running.
const (
	InProgress Status = iota
	XWon
	OWon
	Draw
)

// String gives a short readable name for a status, handy in logs and tests.
//
// Example:
//
//	XWon.String()       // "x_won"
//	fmt.Println(Draw)   // draw
//	Status(9).String()  // "Status(9)"
func (s Status) String() string {
	switch s {
	case InProgress:
		return "in_progress"
	case XWon:
		return "x_won"
	case OWon:
		return "o_won"
	case Draw:
		return "draw"
	default:
		return fmt.Sprintf("Status(%d)", uint8(s))
	}
}

// Game is one tic-tac-toe match: the board, whose turn it is, whether it's
// over, and how many moves have been played. It knows nothing about
// players or networks, only the rules.
type Game struct {
	Board  Board
	Turn   Mark // whose move is next; after a win it stays on the winner
	Status Status
	Moves  int
}

// New starts a fresh game: empty board, X to move.
//
// Example:
//
//	g := New()
//	g.Turn   // X
//	g.Status // InProgress
func New() Game {
	return Game{Turn: X}
}

// Move plays `by` at `cell` (0..8) if the rules allow it. On error nothing
// changes, so the same player can simply try again. The checks run in
// this order: game over → wrong turn → cell out of range → cell taken.
//
// After a valid move it checks for a win first, then a draw, then passes
// the turn. Win is checked before draw, so a winning 9th move counts as a
// win, not a draw.
//
// Example:
//
//	g := New()
//	g.Move(X, 4) // nil: X takes the center, now O's turn
//	g.Move(X, 0) // ErrNotYourTurn
//	g.Move(O, 4) // ErrOccupied
//	g.Move(O, 9) // ErrOutOfRange
func (g *Game) Move(by Mark, cell int) error {
	switch {
	case g.Status != InProgress:
		return ErrGameOver
	case by != g.Turn:
		return ErrNotYourTurn
	case cell < 0 || cell >= len(g.Board):
		return ErrOutOfRange
	case g.Board[cell] != Empty:
		return ErrOccupied
	}

	g.Board[cell] = by
	g.Moves++

	switch {
	case g.Board.Winner() == by:
		if by == X {
			g.Status = XWon
		} else {
			g.Status = OWon
		}
	case g.Board.Full():
		g.Status = Draw
	default:
		g.Turn = by.Other()
	}
	return nil
}
