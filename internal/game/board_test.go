package game

import (
	"fmt"
	"slices"
	"testing"
)

// mustBoard builds a Board from 9 characters ("X", "O" or "."), so tests
// can draw boards as text. It fails the test on bad input.
//
// Example:
//
//	mustBoard(t, "XXX" +
//	             "OO." +
//	             "...")  // X wins the top row
func mustBoard(t *testing.T, s string) Board {
	t.Helper()
	if len(s) != 9 {
		t.Fatalf("mustBoard: %q has %d chars, want 9", s, len(s))
	}
	var b Board
	for i := range s {
		m, err := ParseMark(s[i : i+1])
		if err != nil {
			t.Fatalf("mustBoard: %v", err)
		}
		b[i] = m
	}
	return b
}

// TestWinnerEveryLine checks that each of the 8 lines is a win, for both X
// and O (16 sub-tests in total).
//
// Example:
//
//	X filling cells 0,4,8 → Winner() == X
func TestWinnerEveryLine(t *testing.T) {
	for _, m := range []Mark{X, O} {
		for _, l := range lines {
			t.Run(fmt.Sprintf("%v_%v", m, l), func(t *testing.T) {
				var b Board
				for _, i := range l {
					b[i] = m
				}
				if got := b.Winner(); got != m {
					t.Errorf("Winner() = %v, want %v\n%v", got, m, b)
				}
			})
		}
	}
}

// TestWinner checks whole boards: no winner yet, empty, full draw and full
// with a winner.
//
// Example:
//
//	"XOXXOOOXX" (full, no line) → Empty
func TestWinner(t *testing.T) {
	tests := []struct {
		name  string
		board string
		want  Mark
	}{
		{"empty board", ".........", Empty},
		{"in progress", "XO.X.O...", Empty},
		{"two in a row only", "XX.OO....", Empty},
		{"full draw", "XOXXOOOXX", Empty},
		{"full X wins", "XXXOOXXOO", X},
		{"O wins diagonal", "OXXXOX..O", O},
		{"O wins middle column", "XO.XO..O.", O},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mustBoard(t, tt.board).Winner(); got != tt.want {
				t.Errorf("Winner(%q) = %v, want %v", tt.board, got, tt.want)
			}
		})
	}
}

// TestFull checks that only a board with no "." left counts as full.
//
// Example:
//
//	"XOXXOOOXX" → true, "XOXXOOOX." → false
func TestFull(t *testing.T) {
	tests := []struct {
		name  string
		board string
		want  bool
	}{
		{"empty", ".........", false},
		{"one cell left", "XOXXOOOX.", false},
		{"full draw", "XOXXOOOXX", true},
		{"full with winner", "XXXOOXXOO", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mustBoard(t, tt.board).Full(); got != tt.want {
				t.Errorf("Full(%q) = %v, want %v", tt.board, got, tt.want)
			}
		})
	}
}

// TestFree checks that Free lists the empty cells in order.
//
// Example:
//
//	"X.O.X...." → [1 3 5 6 7 8]
func TestFree(t *testing.T) {
	tests := []struct {
		name  string
		board string
		want  []int
	}{
		{"empty", ".........", []int{0, 1, 2, 3, 4, 5, 6, 7, 8}},
		{"some taken", "X.O.X....", []int{1, 3, 5, 6, 7, 8}},
		{"one left", "XOXXOOOX.", []int{8}},
		{"full", "XOXXOOOXX", []int{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mustBoard(t, tt.board).Free(); !slices.Equal(got, tt.want) {
				t.Errorf("Free(%q) = %v, want %v", tt.board, got, tt.want)
			}
		})
	}
}

// TestBoardIsCopied shows that a Board is a value: changing a copy leaves
// the original untouched (unlike a slice).
//
// Example:
//
//	c := b; c[0] = X  // b[0] is still Empty
func TestBoardIsCopied(t *testing.T) {
	var b Board
	c := b
	c[0] = X
	if b[0] != Empty {
		t.Fatalf("original changed through copy: b[0] = %v", b[0])
	}
}
