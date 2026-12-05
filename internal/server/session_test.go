package server

import (
	"errors"
	"testing"
	"time"

	"github.com/cuzup/tiktactoe/internal/game"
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

// TestSessionInvalidMoves sends every kind of bad message mid-game, checks
// each gets the right error code, and that the game then finishes
// normally with the turn unchanged.
//
// Example:
//
//	X:4, then X:0 (not X's turn) → not_your_turn
//	O:4 (taken) → cell_taken; O:9 → bad_cell; O:{} → bad_message
func TestSessionInvalidMoves(t *testing.T) {
	x, o := startGame(t, startServer(t, testConfig()).addr)

	x.send(protocol.NewMove(4))
	x.expect(protocol.TypeState)
	o.expect(protocol.TypeState)

	tests := []struct {
		name string
		from *testClient
		msg  protocol.Msg
		code protocol.Code
	}{
		{"X moves out of turn", x, protocol.NewMove(0), protocol.CodeNotYourTurn},
		{"cell taken", o, protocol.NewMove(4), protocol.CodeCellTaken},
		{"cell -1", o, protocol.NewMove(-1), protocol.CodeBadCell},
		{"cell 9", o, protocol.NewMove(9), protocol.CodeBadCell},
		{"move without cell", o, protocol.Msg{Type: protocol.TypeMove}, protocol.CodeBadMessage},
		{"unknown type", o, protocol.Msg{Type: "dance"}, protocol.CodeBadMessage},
		{"hello mid-game", x, protocol.NewHello("again"), protocol.CodeBadMessage},
		{"requeue mid-game", o, protocol.NewRequeue(), protocol.CodeBadMessage},
	}
	for _, tt := range tests {
		tt.from.send(tt.msg)
		tt.from.expectError(tt.code)
	}

	// Still O's turn; finish the game: O:0 X:3 O:8 X:5 → X wins middle row.
	o.send(protocol.NewMove(0))
	for _, c := range []*testClient{x, o} {
		if st := c.expect(protocol.TypeState); st.Turn != "X" || st.Board != "O...X...." {
			t.Fatalf("%s: state = %+v, want O at 0, X at 4, X to move", c.name, st)
		}
	}
	play(t, x, o, 3, 8, 5)
	expectGameOver(t, x, protocol.ResultWin, protocol.ReasonLine, "O..XXX..O")
	expectGameOver(t, o, protocol.ResultLose, protocol.ReasonLine, "O..XXX..O")
}

// TestMoveErrorCode checks the mapping from game rule errors to protocol
// codes, including wrapped errors.
//
// Example:
//
//	game.ErrOccupied → cell_taken
func TestMoveErrorCode(t *testing.T) {
	tests := []struct {
		err  error
		want protocol.Code
	}{
		{game.ErrOccupied, protocol.CodeCellTaken},
		{game.ErrOutOfRange, protocol.CodeBadCell},
		{game.ErrNotYourTurn, protocol.CodeNotYourTurn},
		{game.ErrGameOver, protocol.CodeGameOver},
		{errors.Join(errors.New("context"), game.ErrOccupied), protocol.CodeCellTaken},
		{errors.New("something else"), protocol.CodeBadMessage},
	}
	for _, tt := range tests {
		if got := moveErrorCode(tt.err); got != tt.want {
			t.Errorf("moveErrorCode(%v) = %s, want %s", tt.err, got, tt.want)
		}
	}
}

// TestSessionOpponentDisconnects kills one client mid-game; the other wins
// by opponent_left.
//
// Example:
//
//	X:4, then O's connection drops → X gets game_over{win, opponent_left}
func TestSessionOpponentDisconnects(t *testing.T) {
	x, o := startGame(t, startServer(t, testConfig()).addr)
	play(t, x, o, 4, 0) // the last move (O:0) isn't checked by play
	x.expect(protocol.TypeState)
	o.expect(protocol.TypeState)

	o.close()
	expectGameOver(t, x, protocol.ResultWin, protocol.ReasonOpponentLeft, "O...X....")
}

// TestSessionQuit checks that quit forfeits the game, whether or not it's
// the quitter's turn, and that the quitter's connection is closed.
//
// Example:
//
//	X quits on X's turn → O wins by opponent_left
//	O quits on X's turn → X wins by opponent_left
func TestSessionQuit(t *testing.T) {
	tests := []struct {
		name       string
		xQuits     bool
		wantWinner string
	}{
		{"current player quits", true, "O"},
		{"waiting player quits", false, "X"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x, o := startGame(t, startServer(t, testConfig()).addr)
			quitter, stayer := o, x
			if tt.xQuits {
				quitter, stayer = x, o
			}
			quitter.send(protocol.NewQuit())
			quitter.expectClosed()
			expectGameOver(t, stayer, protocol.ResultWin, protocol.ReasonOpponentLeft, ".........")
		})
	}
}

// TestSessionBothLeave closes both clients at the same moment and checks
// the session still ends (no goroutine stuck waiting forever).
//
// Example:
//
//	x.close(); o.close() → games_active drops back to 0
func TestSessionBothLeave(t *testing.T) {
	ts := startServer(t, testConfig())
	x, o := startGame(t, ts.addr)
	if ts.gamesActive.Load() != 1 {
		t.Fatalf("games active = %d, want 1", ts.gamesActive.Load())
	}
	x.close()
	o.close()
	waitFor(t, func() bool { return ts.gamesActive.Load() == 0 })
}

// TestSessionTurnTimeout checks that a player who doesn't move in time
// loses, even if they keep sending invalid moves.
//
// Example:
//
//	TurnTimeout 100ms, X only sends cell 9 → X lose/timeout, O win/timeout
func TestSessionTurnTimeout(t *testing.T) {
	cfg := testConfig()
	cfg.TurnTimeout = 100 * time.Millisecond
	x, o := startGame(t, startServer(t, cfg).addr)

	start := time.Now()
	for range 3 { // invalid moves don't buy more time
		x.send(protocol.NewMove(9))
		x.expectError(protocol.CodeBadCell)
		time.Sleep(20 * time.Millisecond)
	}
	expectGameOver(t, x, protocol.ResultLose, protocol.ReasonTimeout, ".........")
	expectGameOver(t, o, protocol.ResultWin, protocol.ReasonTimeout, ".........")
	if took := time.Since(start); took > time.Second {
		t.Fatalf("timeout took %v, want about 100ms", took)
	}
}

// TestSessionTimerResetsOnValidMove checks each valid move gives the next
// player a fresh TurnTimeout, so a slow but steady game isn't cut off.
//
// Example:
//
//	TurnTimeout 300ms, each move after 150ms, 3 moves (450ms total) → no timeout
func TestSessionTimerResetsOnValidMove(t *testing.T) {
	cfg := testConfig()
	cfg.TurnTimeout = 300 * time.Millisecond
	x, o := startGame(t, startServer(t, cfg).addr)

	movers := []*testClient{x, o, x}
	for i, cell := range []int{0, 4, 8} {
		time.Sleep(150 * time.Millisecond)
		movers[i].send(protocol.NewMove(cell))
		x.expect(protocol.TypeState)
		o.expect(protocol.TypeState)
	}
}

// finishQuickGame plays X:0 O:3 X:1 O:4 X:2 (X wins) and reads both
// game_over messages.
//
// Example:
//
//	x, o := startGame(t, addr)
//	finishQuickGame(t, x, o) // both now in the post-game stage
func finishQuickGame(t *testing.T, x, o *testClient) {
	t.Helper()
	play(t, x, o, 0, 3, 1, 4, 2)
	expectGameOver(t, x, protocol.ResultWin, protocol.ReasonLine, "")
	expectGameOver(t, o, protocol.ResultLose, protocol.ReasonLine, "")
}

// TestRequeuePlaysAgain checks two players can play a second game on the
// same connections.
//
// Example:
//
//	game 1 ends; X requeues → waiting; O requeues → both get match_start (game 2)
func TestRequeuePlaysAgain(t *testing.T) {
	x, o := startGame(t, startServer(t, testConfig()).addr)
	finishQuickGame(t, x, o)

	x.send(protocol.NewRequeue())
	x.expect(protocol.TypeWaiting)
	o.send(protocol.NewRequeue())

	ms1 := x.expect(protocol.TypeMatchStart)
	ms2 := o.expect(protocol.TypeMatchStart)
	if ms1.GameID != ms2.GameID || ms1.GameID < 2 {
		t.Fatalf("second game IDs %d and %d, want the same ID >= 2", ms1.GameID, ms2.GameID)
	}
	x.expect(protocol.TypeState)
	o.expect(protocol.TypeState)
}

// TestRequeueMeetsWaitingPlayer checks a requeued player is matched with
// someone already waiting.
//
// Example:
//
//	cid waiting; ann and bob finish; ann requeues → ann vs cid
func TestRequeueMeetsWaitingPlayer(t *testing.T) {
	addr := startServer(t, testConfig()).addr
	x, o := startGame(t, addr)

	c := dial(t, addr)
	c.hello("cid")
	c.expect(protocol.TypeWaiting)

	finishQuickGame(t, x, o)
	x.send(protocol.NewRequeue())
	if ms := x.expect(protocol.TypeMatchStart); ms.Opponent != "cid" {
		t.Fatalf("opponent = %q, want cid", ms.Opponent)
	}
	c.expect(protocol.TypeMatchStart)
}

// TestPostGameMessages checks what happens to other messages after a game:
// a move gets game_over, junk gets bad_message, quit closes.
//
// Example:
//
//	move after the game → error{game_over}; quit → closed
func TestPostGameMessages(t *testing.T) {
	x, o := startGame(t, startServer(t, testConfig()).addr)
	finishQuickGame(t, x, o)

	x.send(protocol.NewMove(5))
	x.expectError(protocol.CodeGameOver)
	x.send(protocol.NewHello("again"))
	x.expectError(protocol.CodeBadMessage)
	x.send(protocol.NewQuit())
	x.expectClosed()
}

// TestPostGameTimeout checks a player who does nothing after a game is
// closed once PostGameTimeout passes.
//
// Example:
//
//	PostGameTimeout 100ms, no requeue → connection closed
func TestPostGameTimeout(t *testing.T) {
	cfg := testConfig()
	cfg.PostGameTimeout = 100 * time.Millisecond
	x, o := startGame(t, startServer(t, cfg).addr)
	finishQuickGame(t, x, o)
	x.expectClosed()
	o.expectClosed()
}
