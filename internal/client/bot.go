package client

import (
	"math/rand/v2"

	"github.com/cuzup/tiktactoe/internal/game"
)

// Cells by role, used by ChooseMove.
var (
	center  = 4
	corners = []int{0, 2, 6, 8}
)

// ChooseMove picks a cell for me on board b, in this order of preference:
//  1. a move that wins right now
//  2. a move that blocks the opponent's immediate win
//  3. the center
//  4. a random free corner
//  5. any random free cell
//
// It returns -1 only if the board is full. rnd picks among equal choices;
// pass a seeded one in tests to make them repeatable.
//
// Example:
//
//	X X .
//	O O .   ChooseMove(b, game.X, rnd) → 2 (win the top row)
//	. . .   ChooseMove(b, game.O, rnd) → 5 (win the middle row)
func ChooseMove(b game.Board, me game.Mark, rnd *rand.Rand) int {
	free := b.Free()
	if len(free) == 0 {
		return -1
	}
	if cell := winningMove(b, me); cell >= 0 {
		return cell
	}
	if cell := winningMove(b, me.Other()); cell >= 0 {
		return cell // take the square the opponent needs
	}
	if b[center] == game.Empty {
		return center
	}
	var freeCorners []int
	for _, c := range corners {
		if b[c] == game.Empty {
			freeCorners = append(freeCorners, c)
		}
	}
	if len(freeCorners) > 0 {
		return freeCorners[rnd.IntN(len(freeCorners))]
	}
	return free[rnd.IntN(len(free))]
}

// winningMove returns a free cell that would complete a line for m, or -1.
// It tries each move on a copy of the board: Board is an array, so
// "try := b" copies all 9 cells and b itself never changes.
//
// Example:
//
//	X X .
//	. . .   winningMove(b, game.X) → 2
//	. . .   winningMove(b, game.O) → -1
func winningMove(b game.Board, m game.Mark) int {
	for _, cell := range b.Free() {
		try := b
		try[cell] = m
		if try.Winner() == m {
			return cell
		}
	}
	return -1
}
