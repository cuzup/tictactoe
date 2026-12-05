package game

import (
	"errors"
	"testing"
)

// TestEmptyIsZeroValue checks that a Mark with no value set is Empty, so a
// brand-new Board starts with nine empty cells.
//
// Example:
//
//	var m Mark // m == Empty
func TestEmptyIsZeroValue(t *testing.T) {
	var m Mark
	if m != Empty {
		t.Fatalf("zero Mark = %v, want Empty", m)
	}
}

// TestMarkOther checks that Other swaps players and leaves Empty alone.
//
// Example:
//
//	X → O, O → X, Empty → Empty
func TestMarkOther(t *testing.T) {
	tests := []struct {
		in, want Mark
	}{
		{X, O},
		{O, X},
		{Empty, Empty},
	}
	for _, tt := range tests {
		if got := tt.in.Other(); got != tt.want {
			t.Errorf("%v.Other() = %v, want %v", tt.in, got, tt.want)
		}
	}
}

// TestMarkString checks the text form of every mark, plus an invalid one.
//
// Example:
//
//	Empty → ".", X → "X", Mark(7) → "Mark(7)"
func TestMarkString(t *testing.T) {
	tests := []struct {
		in   Mark
		want string
	}{
		{Empty, "."},
		{X, "X"},
		{O, "O"},
		{Mark(7), "Mark(7)"},
	}
	for _, tt := range tests {
		if got := tt.in.String(); got != tt.want {
			t.Errorf("Mark(%d).String() = %q, want %q", uint8(tt.in), got, tt.want)
		}
	}
}

// TestParseMarkRoundTrip checks that turning a mark into text and back
// gives the same mark.
//
// Example:
//
//	X → "X" → X
func TestParseMarkRoundTrip(t *testing.T) {
	for _, m := range []Mark{Empty, X, O} {
		got, err := ParseMark(m.String())
		if err != nil {
			t.Fatalf("ParseMark(%q) error: %v", m.String(), err)
		}
		if got != m {
			t.Errorf("ParseMark(%q) = %v, want %v", m.String(), got, m)
		}
	}
}

// TestParseMarkInvalid checks that text which isn't exactly "X", "O" or "."
// is rejected with ErrInvalidMark.
//
// Example:
//
//	ParseMark("x")  // error (lowercase)
//	ParseMark("XO") // error (too long)
func TestParseMarkInvalid(t *testing.T) {
	for _, s := range []string{"", "x", "o", "XO", " ", "-"} {
		if _, err := ParseMark(s); !errors.Is(err, ErrInvalidMark) {
			t.Errorf("ParseMark(%q) error = %v, want ErrInvalidMark", s, err)
		}
	}
}
