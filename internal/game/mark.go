package game

import (
	"errors"
	"fmt"
)

// ErrInvalidMark is returned (wrapped) when text isn't "X", "O" or ".".
// Callers check for it with errors.Is.
//
// Example:
//
//	_, err := ParseMark("x")
//	errors.Is(err, ErrInvalidMark) // true
var ErrInvalidMark = errors.New("game: invalid mark")

// Mark is the content of a board cell, or the identity of a player.
type Mark uint8

// Empty must stay first (= 0) so that the zero value of a Board is an
// empty board.
const (
	Empty Mark = iota
	X
	O
)

// Other returns the opponent's mark. Empty has no opponent, so it stays Empty.
//
// Example:
//
//	X.Other()     // O
//	O.Other()     // X
//	Empty.Other() // Empty
func (m Mark) Other() Mark {
	switch m {
	case X:
		return O
	case O:
		return X
	default:
		return Empty
	}
}

// String turns a mark into the one-character text used on the wire and in
// the terminal. Empty becomes "." so a whole board fits in a fixed-width
// string like "X.O......". Because of this method, Mark satisfies
// fmt.Stringer and prints nicely with fmt.
//
// Example:
//
//	X.String()        // "X"
//	Empty.String()    // "."
//	fmt.Println(O)    // O
//	Mark(7).String()  // "Mark(7)" (invalid value, shown so bugs are visible)
func (m Mark) String() string {
	switch m {
	case X:
		return "X"
	case O:
		return "O"
	case Empty:
		return "."
	default:
		return fmt.Sprintf("Mark(%d)", uint8(m))
	}
}

// ParseMark is the reverse of String: it turns "X", "O" or "." back into a
// Mark. Anything else (including lowercase) is an error.
//
// Example:
//
//	ParseMark("X") // X, nil
//	ParseMark(".") // Empty, nil
//	ParseMark("x") // Empty, error `game: invalid mark "x"`
func ParseMark(s string) (Mark, error) {
	switch s {
	case "X":
		return X, nil
	case "O":
		return O, nil
	case ".":
		return Empty, nil
	default:
		return Empty, fmt.Errorf("%w %q", ErrInvalidMark, s)
	}
}
