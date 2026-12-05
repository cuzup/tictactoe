import type { Mark } from "@/lib/protocol";

/** One square: a mark, or null when empty. */
export type Square = Mark | null;

/** The 9 squares, numbered left to right, top to bottom (0..8). */
export type Board = readonly Square[];

/** The 8 ways to win: 3 rows, 3 columns, 2 diagonals (same as the Go server). */
export const LINES: readonly (readonly [number, number, number])[] = [
  [0, 1, 2], [3, 4, 5], [6, 7, 8], // rows
  [0, 3, 6], [1, 4, 7], [2, 5, 8], // columns
  [0, 4, 8], [2, 4, 6],            // diagonals
];

/**
 * emptyBoard returns 9 empty squares.
 *
 * Example: emptyBoard() → [null, null, null, null, null, null, null, null, null]
 */
export function emptyBoard(): Board {
  return Array<Square>(9).fill(null);
}

/**
 * parseBoard turns the server's 9-character board into squares. Anything
 * that isn't "X" or "O" counts as empty.
 *
 * Example: parseBoard("X.O......") → ["X", null, "O", null, ...]
 */
export function parseBoard(s: string): Board {
  return Array.from({ length: 9 }, (_, i) => {
    const c = s[i];
    return c === "X" || c === "O" ? c : null;
  });
}

/**
 * winningLine returns the three squares of a completed line, or null. The
 * UI uses it to highlight how the game was won.
 *
 * Example:
 *
 *   X X X
 *   O O .   winningLine(b) → [0, 1, 2]
 *   . . .
 */
export function winningLine(board: Board): readonly [number, number, number] | null {
  for (const line of LINES) {
    const [a, b, c] = line;
    if (board[a] !== null && board[a] === board[b] && board[a] === board[c]) {
      return line;
    }
  }
  return null;
}

/**
 * freeCells lists the empty squares in order.
 *
 * Example: freeCells(parseBoard("X.O.X....")) → [1, 3, 5, 6, 7, 8]
 */
export function freeCells(board: Board): number[] {
  return board.flatMap((sq, i) => (sq === null ? [i] : []));
}

/**
 * otherMark gives the opponent's mark.
 *
 * Example: otherMark("X") → "O"
 */
export function otherMark(m: Mark): Mark {
  return m === "X" ? "O" : "X";
}
