package client

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/cuzup/tiktactoe/internal/game"
)

// testRand returns a random source with a fixed seed, so tests that
// involve random choices give the same result every run.
//
// Example:
//
//	rnd := testRand() // same sequence every time
func testRand() *rand.Rand {
	return rand.New(rand.NewPCG(1, 2))
}

// mustBoard parses a 9-character board, failing the test on bad input.
//
// Example:
//
//	mustBoard(t, "XX.OO....")
func mustBoard(t *testing.T, s string) game.Board {
	t.Helper()
	b, err := game.ParseBoard(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestChooseMove checks each rule of the strategy, and that winning beats
// blocking when both are possible.
//
// Example:
//
//	"XX.OO...." as X → 2 (win), as O → 5 (win)
func TestChooseMove(t *testing.T) {
	tests := []struct {
		name  string
		board string
		me    game.Mark
		want  []int // any of these is right
	}{
		{"take the win", "XX.O.O...", game.X, []int{2}},
		{"win beats block", "XX.OO....", game.O, []int{5}},
		{"block a row", "OO..X....", game.X, []int{2}},
		{"block a column", "O...X.O..", game.X, []int{3}},
		{"block a diagonal", "X...X..O.", game.O, []int{8}},
		{"take the center", "X........", game.O, []int{4}},
		{"then a corner", "....X....", game.O, []int{0, 2, 6, 8}},
		{"any cell when no corner is left", "XOX.O.OXX", game.X, []int{3, 5}},
		{"last free cell", "XOXXOOOX.", game.X, []int{8}},
		{"full board", "XOXXOOOXX", game.O, []int{-1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ChooseMove(mustBoard(t, tt.board), tt.me, testRand())
			if !slices.Contains(tt.want, got) {
				t.Fatalf("ChooseMove(%s, %v) = %d, want one of %v", tt.board, tt.me, got, tt.want)
			}
		})
	}
}

// TestChooseMoveNeverPicksTakenCell plays many random-ish games between
// two bots and checks every chosen move is legal.
//
// Example:
//
//	200 games, bot vs bot → no ErrOccupied, no ErrOutOfRange
func TestChooseMoveNeverPicksTakenCell(t *testing.T) {
	rnd := testRand()
	for range 200 {
		g := game.New()
		for g.Status == game.InProgress {
			cell := ChooseMove(g.Board, g.Turn, rnd)
			if err := g.Move(g.Turn, cell); err != nil {
				t.Fatalf("on %s, %v chose %d: %v", g.Board, g.Turn, cell, err)
			}
		}
	}
}

// TestTwoBotsMostlyDraw checks the strategy is decent: two copies of it
// should nearly always draw. It isn't perfect (it doesn't see "forks",
// where one move makes two threats at once), so a few losses are allowed.
//
// Example:
//
//	100 games bot vs bot → at least 80 draws
func TestTwoBotsMostlyDraw(t *testing.T) {
	rnd := testRand()
	draws := 0
	for range 100 {
		g := game.New()
		for g.Status == game.InProgress {
			g.Move(g.Turn, ChooseMove(g.Board, g.Turn, rnd))
		}
		if g.Status == game.Draw {
			draws++
		}
	}
	t.Logf("%d/100 draws", draws)
	if draws < 80 {
		t.Fatalf("%d/100 draws, want at least 80", draws)
	}
}
