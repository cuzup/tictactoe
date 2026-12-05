package game

import (
	"errors"
	"testing"
)

// play makes the given moves in order, starting with X and alternating,
// and fails the test if any move is rejected.
//
// Example:
//
//	g := New()
//	play(t, &g, 0, 3, 1) // X→0, O→3, X→1
func play(t *testing.T, g *Game, cells ...int) {
	t.Helper()
	for _, c := range cells {
		if err := g.Move(g.Turn, c); err != nil {
			t.Fatalf("Move(%v, %d) after %v: %v", g.Turn, c, g.Board, err)
		}
	}
}

// TestNew checks the starting state: empty board, X to move, still running.
//
// Example:
//
//	New() → {Board: ".........", Turn: X, Status: InProgress, Moves: 0}
func TestNew(t *testing.T) {
	g := New()
	if g.Board != (Board{}) || g.Turn != X || g.Status != InProgress || g.Moves != 0 {
		t.Fatalf("New() = %+v, want empty board, X to move, in progress", g)
	}
}

// TestMoveSwitchesTurn checks that a valid move places the mark, counts it
// and hands the turn to the other player.
//
// Example:
//
//	X plays 4 → board "....X....", Turn O, Moves 1
func TestMoveSwitchesTurn(t *testing.T) {
	g := New()
	if err := g.Move(X, 4); err != nil {
		t.Fatalf("Move(X, 4): %v", err)
	}
	if g.Board.String() != "....X...." || g.Turn != O || g.Moves != 1 || g.Status != InProgress {
		t.Fatalf("after Move(X, 4): %+v", g)
	}
}

// TestMoveErrors checks every way a move can be rejected, and that a
// rejected move leaves the game exactly as it was.
//
// Example:
//
//	O moves first → ErrNotYourTurn
//	X plays 9     → ErrOutOfRange
func TestMoveErrors(t *testing.T) {
	tests := []struct {
		name  string
		setup []int // valid moves played first (X, O, X, ...)
		by    Mark
		cell  int
		want  error
	}{
		{"O moves first", nil, O, 0, ErrNotYourTurn},
		{"X moves twice", []int{0}, X, 1, ErrNotYourTurn},
		{"Empty can't move", nil, Empty, 0, ErrNotYourTurn},
		{"cell -1", nil, X, -1, ErrOutOfRange},
		{"cell 9", nil, X, 9, ErrOutOfRange},
		{"cell taken by X", []int{4}, O, 4, ErrOccupied},
		{"cell taken by self", []int{4, 0}, X, 4, ErrOccupied},
		{"move after win", []int{0, 3, 1, 4, 2}, O, 8, ErrGameOver},
		{"move after draw", []int{0, 1, 2, 4, 3, 5, 7, 6, 8}, X, 0, ErrGameOver},
		{"wrong turn after game over", []int{0, 3, 1, 4, 2}, X, 8, ErrGameOver},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := New()
			play(t, &g, tt.setup...)
			before := g

			err := g.Move(tt.by, tt.cell)
			if !errors.Is(err, tt.want) {
				t.Fatalf("Move(%v, %d) = %v, want %v", tt.by, tt.cell, err, tt.want)
			}
			if g != before {
				t.Errorf("rejected move changed the game:\nbefore %+v\nafter  %+v", before, g)
			}
		})
	}
}

// TestGameEndings plays whole games and checks the final status, board,
// move count and whose turn it is.
//
// Example:
//
//	X:0 O:3 X:1 O:4 X:2 → X wins the top row in 5 moves
func TestGameEndings(t *testing.T) {
	tests := []struct {
		name   string
		moves  []int
		status Status
		board  string
		turn   Mark // winner keeps the turn; on a draw it's the last mover
	}{
		{
			name:   "X wins top row",
			moves:  []int{0, 3, 1, 4, 2},
			status: XWon,
			board:  "XXXOO....",
			turn:   X,
		},
		{
			name:   "O wins middle row",
			moves:  []int{0, 3, 1, 4, 8, 5},
			status: OWon,
			board:  "XX.OOO..X",
			turn:   O,
		},
		{
			name:   "draw",
			moves:  []int{0, 1, 2, 4, 3, 5, 7, 6, 8},
			status: Draw,
			board:  "XOXXOOOXX",
			turn:   X,
		},
		{
			// The board is full AND X has a line: must be a win, not a draw.
			name:   "X wins on the 9th move",
			moves:  []int{0, 1, 2, 3, 4, 5, 7, 6, 8},
			status: XWon,
			board:  "XOXOXOOXX",
			turn:   X,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := New()
			play(t, &g, tt.moves...)
			if g.Status != tt.status {
				t.Errorf("Status = %v, want %v", g.Status, tt.status)
			}
			if got := g.Board.String(); got != tt.board {
				t.Errorf("Board = %q, want %q", got, tt.board)
			}
			if g.Moves != len(tt.moves) {
				t.Errorf("Moves = %d, want %d", g.Moves, len(tt.moves))
			}
			if g.Turn != tt.turn {
				t.Errorf("Turn = %v, want %v", g.Turn, tt.turn)
			}
		})
	}
}

// TestStatusString checks the readable names of every status.
//
// Example:
//
//	XWon → "x_won"
func TestStatusString(t *testing.T) {
	tests := []struct {
		in   Status
		want string
	}{
		{InProgress, "in_progress"},
		{XWon, "x_won"},
		{OWon, "o_won"},
		{Draw, "draw"},
		{Status(9), "Status(9)"},
	}
	for _, tt := range tests {
		if got := tt.in.String(); got != tt.want {
			t.Errorf("Status(%d).String() = %q, want %q", uint8(tt.in), got, tt.want)
		}
	}
}
