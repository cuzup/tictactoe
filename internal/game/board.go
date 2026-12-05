package game

// Board is the 3×3 grid stored as 9 cells, numbered left to right, top to
// bottom:
//
//	0 | 1 | 2
//	--+---+--
//	3 | 4 | 5
//	--+---+--
//	6 | 7 | 8
//
// It is an array, not a slice, so assigning or passing a Board copies all
// 9 cells. The zero value is an empty board.
type Board [9]Mark

// lines lists the 8 ways to win: 3 rows, 3 columns and 2 diagonals.
var lines = [8][3]int{
	{0, 1, 2}, {3, 4, 5}, {6, 7, 8}, // rows
	{0, 3, 6}, {1, 4, 7}, {2, 5, 8}, // columns
	{0, 4, 8}, {2, 4, 6}, // diagonals
}

// Winner returns the mark that has three in a row, or Empty if nobody has.
// A line of three Empty cells does not count as a win.
//
// Example:
//
//	X X X
//	O O .   → Winner() == X
//	. . .
//
//	X O X
//	. . .   → Winner() == Empty (no line yet)
//	. . .
func (b Board) Winner() Mark {
	for _, l := range lines {
		m := b[l[0]]
		if m != Empty && m == b[l[1]] && m == b[l[2]] {
			return m
		}
	}
	return Empty
}

// Full reports whether every cell is taken, i.e. no move is left.
//
// Example:
//
//	X O X
//	X O O   → Full() == true
//	O X X
//
//	X O .   → Full() == false (cell 2 is free)
func (b Board) Full() bool {
	for _, m := range b {
		if m == Empty {
			return false
		}
	}
	return true
}

// Free returns the numbers of the empty cells, in increasing order. Bots
// use it to pick a move.
//
// Example:
//
//	X . O
//	. X .   → Free() == [1 3 5 6 7 8]
//	. . .
func (b Board) Free() []int {
	free := make([]int, 0, len(b))
	for i, m := range b {
		if m == Empty {
			free = append(free, i)
		}
	}
	return free
}
