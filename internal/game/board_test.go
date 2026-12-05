package game

import (
	"errors"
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
	b, err := ParseBoard(s)
	if err != nil {
		t.Fatalf("mustBoard: %v", err)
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

// TestBoardString checks the 9-character wire form of a few boards.
//
// Example:
//
//	X at 0 and 4, O at 2 → "X.O.X...."
func TestBoardString(t *testing.T) {
	var empty Board
	if got := empty.String(); got != "........." {
		t.Errorf("empty.String() = %q, want %q", got, ".........")
	}

	var b Board
	b[0], b[2], b[4] = X, O, X
	if got := b.String(); got != "X.O.X...." {
		t.Errorf("String() = %q, want %q", got, "X.O.X....")
	}

	if got := fmt.Sprint(b); got != "X.O.X...." {
		t.Errorf("fmt.Sprint(b) = %q, want %q (Stringer not used?)", got, "X.O.X....")
	}
}

// TestParseBoardRoundTrip checks that text → Board → text gives back the
// same text.
//
// Example:
//
//	"XOXXOOOXX" → Board → "XOXXOOOXX"
func TestParseBoardRoundTrip(t *testing.T) {
	for _, s := range []string{".........", "X.O.X....", "XOXXOOOXX", "OOOOOOOOO"} {
		b, err := ParseBoard(s)
		if err != nil {
			t.Fatalf("ParseBoard(%q) error: %v", s, err)
		}
		if got := b.String(); got != s {
			t.Errorf("ParseBoard(%q).String() = %q", s, got)
		}
	}
}

// TestParseBoardInvalid checks that wrong lengths and wrong characters are
// rejected with ErrBadBoard, and that a bad character also reports
// ErrInvalidMark underneath.
//
// Example:
//
//	"X.O"       → ErrBadBoard (too short)
//	"X.O.x...." → ErrBadBoard + ErrInvalidMark (lowercase x)
func TestParseBoardInvalid(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		badMark bool // the error should also wrap ErrInvalidMark
	}{
		{"empty string", "", false},
		{"too short", "X.O", false},
		{"too long", "..........", false},
		{"non-ASCII counts as 2 bytes", "é.......", true},
		{"lowercase", "X.O.x....", true},
		{"space", "X.O. ....", true},
		{"digit", "012345678", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := ParseBoard(tt.in)
			if !errors.Is(err, ErrBadBoard) {
				t.Fatalf("ParseBoard(%q) error = %v, want ErrBadBoard", tt.in, err)
			}
			if got := errors.Is(err, ErrInvalidMark); got != tt.badMark {
				t.Errorf("errors.Is(err, ErrInvalidMark) = %v, want %v (err: %v)", got, tt.badMark, err)
			}
			if b != (Board{}) {
				t.Errorf("ParseBoard(%q) returned non-empty board %v on error", tt.in, b)
			}
		})
	}
}
