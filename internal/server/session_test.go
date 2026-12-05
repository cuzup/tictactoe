package server

import (
	"testing"

	"github.com/cuzup/tiktactoe/internal/protocol"
)

// startGame pairs two clients and checks both receive the opening state:
// an empty board with X to move.
//
// Example:
//
//	x, o := startGame(t, addr) // ready for x to send the first move
func startGame(t *testing.T, addr string) (x, o *testClient) {
	t.Helper()
	x, o = pairUp(t, addr)
	for _, c := range []*testClient{x, o} {
		st := c.expect(protocol.TypeState)
		if st.Board != "........." || st.Turn != "X" || st.LastMove != nil {
			t.Fatalf("opening state = %+v, want empty board, X to move", st)
		}
	}
	return x, o
}

// play makes moves alternately, X first, and checks that after each one
// both clients get the new state. The last move isn't checked here
// because it may end the game.
//
// Example:
//
//	play(t, x, o, 0, 3, 1) // X→0, O→3, then X→1 (result checked by caller)
func play(t *testing.T, x, o *testClient, cells ...int) {
	t.Helper()
	movers := [2]*testClient{x, o}
	turns := [2]string{"O", "X"} // whose turn it is after X / O moves
	for i, cell := range cells {
		movers[i%2].send(protocol.NewMove(cell))
		if i == len(cells)-1 {
			return
		}
		for _, c := range []*testClient{x, o} {
			st := c.expect(protocol.TypeState)
			if st.Turn != turns[i%2] || st.LastMove == nil || *st.LastMove != cell {
				t.Fatalf("%s: state after move %d = %+v", c.name, cell, st)
			}
		}
	}
}

// expectGameOver checks the game_over message a client receives.
//
// Example:
//
//	expectGameOver(t, x, protocol.ResultWin, protocol.ReasonLine, "XXXOO....")
func expectGameOver(t *testing.T, c *testClient, result protocol.Result, reason protocol.Reason, board string) {
	t.Helper()
	m := c.expect(protocol.TypeGameOver)
	if m.Result != result || m.Reason != reason || (board != "" && m.Board != board) {
		t.Fatalf("%s: game_over = %+v, want %s/%s board %q", c.name, m, result, reason, board)
	}
}

// TestSessionXWins plays a scripted game where X takes the top row.
//
// Example:
//
//	X:0 O:3 X:1 O:4 X:2 → X win/line, O lose/line, board "XXXOO...."
func TestSessionXWins(t *testing.T) {
	x, o := startGame(t, startServer(t, testConfig()).addr)
	play(t, x, o, 0, 3, 1, 4, 2)
	expectGameOver(t, x, protocol.ResultWin, protocol.ReasonLine, "XXXOO....")
	expectGameOver(t, o, protocol.ResultLose, protocol.ReasonLine, "XXXOO....")
}

// TestSessionOWins plays a scripted game where O takes the middle row.
//
// Example:
//
//	X:0 O:3 X:1 O:4 X:8 O:5 → O win/line
func TestSessionOWins(t *testing.T) {
	x, o := startGame(t, startServer(t, testConfig()).addr)
	play(t, x, o, 0, 3, 1, 4, 8, 5)
	expectGameOver(t, x, protocol.ResultLose, protocol.ReasonLine, "XX.OOO..X")
	expectGameOver(t, o, protocol.ResultWin, protocol.ReasonLine, "XX.OOO..X")
}

// TestSessionDraw plays a scripted game that fills the board with no line.
//
// Example:
//
//	9 moves → both get draw/draw, board "XOXXOOOXX"
func TestSessionDraw(t *testing.T) {
	x, o := startGame(t, startServer(t, testConfig()).addr)
	play(t, x, o, 0, 1, 2, 4, 3, 5, 7, 6, 8)
	expectGameOver(t, x, protocol.ResultDraw, protocol.ReasonDraw, "XOXXOOOXX")
	expectGameOver(t, o, protocol.ResultDraw, protocol.ReasonDraw, "XOXXOOOXX")
}

// TestSessionWinOnLastCell checks that a winning 9th move is a win, not a
// draw, end to end.
//
// Example:
//
//	X:0 O:1 X:2 O:3 X:4 O:5 X:7 O:6 X:8 → X wins diagonal 0-4-8
func TestSessionWinOnLastCell(t *testing.T) {
	x, o := startGame(t, startServer(t, testConfig()).addr)
	play(t, x, o, 0, 1, 2, 3, 4, 5, 7, 6, 8)
	expectGameOver(t, x, protocol.ResultWin, protocol.ReasonLine, "XOXOXOOXX")
	expectGameOver(t, o, protocol.ResultLose, protocol.ReasonLine, "XOXOXOOXX")
}
