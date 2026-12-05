package server

// Failure matrix (architecture.md §13): where each row is tested.
//
//	#  Situation                          Test
//	1  Only one client connected          TestRow1And13WaitingAloneUntilIdle
//	2  No hello within HandshakeTimeout   TestHandshakeTimeout
//	3  Wrong protocol version             TestHandshakeBadVersion
//	4  Malformed JSON / line > 4 KiB      TestRow4BadLineMidGame, TestHandshakeBadJSON, TestPlayerBadJSON
//	5  Disconnect while queued            TestRow5DisconnectWhileQueued, TestMatchmakerRemovesDisconnected,
//	                                      TestMatchmakerSkipsDeadOnPop
//	6  Disconnect during a game           TestSessionOpponentDisconnects
//	7  Both disconnect at once            TestSessionBothLeave
//	8  Player doesn't move                TestSessionTurnTimeout
//	9  Move out of turn                   TestSessionInvalidMoves
//	10 Occupied / out-of-range cell       TestSessionInvalidMoves
//	11 Client never reads                 TestRow11SlowConsumerMidGame, TestPlayerSlowClient
//	12 Client floods messages             TestRow12FloodWhileQueued, TestPlayerFlood
//	13 Half-open TCP (peer vanished)      TestRow1And13WaitingAloneUntilIdle, TestPlayerIdleTimeout
//	14 Too many connections               TestServerFull
//	15 Accept error (e.g. EMFILE)         TestAcceptBackoff
//	16 Server SIGINT/SIGTERM              TestShutdownTellsEveryone, TestShutdownGraceForceCloses
//	17 Server dies (client side)          client behaviour: tested in Part 2

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/cuzup/tiktactoe/internal/protocol"
)

// TestRow1And13WaitingAloneUntilIdle checks a lone client waits for an
// opponent, and is dropped once IdleTimeout passes with no message. The
// same deadline is what catches a peer that vanished without closing
// (half-open TCP): the server just hears nothing.
//
// Example:
//
//	IdleTimeout 150ms, ann alone and silent → waiting, then closed
func TestRow1And13WaitingAloneUntilIdle(t *testing.T) {
	cfg := testConfig()
	cfg.IdleTimeout = 150 * time.Millisecond
	c := dial(t, startServer(t, cfg).addr)
	c.hello("ann")
	c.expect(protocol.TypeWaiting)

	start := time.Now()
	c.expectClosed()
	if waited := time.Since(start); waited < 100*time.Millisecond {
		t.Fatalf("closed after %v, want about 150ms", waited)
	}
}

// TestRow4BadLineMidGame checks that a garbage line or an over-long line
// during a game disconnects the sender, and the opponent wins.
//
// Example:
//
//	X sends "garbage" → X: error{bad_message}, closed; O: win/opponent_left
//	X sends 5 KiB line → X closed; O: win/opponent_left
func TestRow4BadLineMidGame(t *testing.T) {
	tests := []struct {
		name      string
		line      string
		wantError bool // the error reply is only reliable if the whole line was read
	}{
		{"garbage", "garbage\n", true},
		{"line over 4 KiB", strings.Repeat("a", 5*1024) + "\n", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x, o := startGame(t, startServer(t, testConfig()).addr)
			x.sendRaw(tt.line)
			if tt.wantError {
				x.expectError(protocol.CodeBadMessage)
			}
			x.expectClosed()
			expectGameOver(t, o, protocol.ResultWin, protocol.ReasonOpponentLeft, ".........")
		})
	}
}

// TestRow5DisconnectWhileQueued checks, over real TCP, that a client who
// leaves the queue is never paired: the next two clients get each other.
//
// Example:
//
//	ann waits, ann hangs up; bob and cid connect → bob vs cid
func TestRow5DisconnectWhileQueued(t *testing.T) {
	ts := startServer(t, testConfig())
	a := dial(t, ts.addr)
	a.hello("ann")
	a.expect(protocol.TypeWaiting)
	a.close()
	waitFor(t, func() bool { return ts.Stats().Waiting == 0 })

	b := dial(t, ts.addr)
	b.hello("bob")
	b.expect(protocol.TypeWaiting)
	c := dial(t, ts.addr)
	c.hello("cid")
	if ms := c.expect(protocol.TypeMatchStart); ms.Opponent != "bob" {
		t.Fatalf("cid's opponent = %q, want bob", ms.Opponent)
	}
}

// TestRow11SlowConsumerMidGame checks that a player who stops reading is
// disconnected once its send buffer fills, and its opponent wins. Over
// real TCP the kernel buffers hide this, so O's side here is an
// in-memory pipe that never reads.
//
// Example:
//
//	O spams moves out of turn but never reads the errors
//	→ O's send buffer fills, O closed (errSlow), X: win/opponent_left
func TestRow11SlowConsumerMidGame(t *testing.T) {
	srv := New(testConfig(), discardLog)
	ctx, cancel := context.WithCancel(context.Background())

	x, xc := pipePlayer(t, 1)

	oServer, oClient := net.Pipe()
	defer oClient.Close()
	o := newPlayer(2, oServer, testConfig(), discardLog)
	o.Name = "o"
	o.start()

	sessionDone := make(chan struct{})
	go func() {
		defer close(sessionDone)
		srv.runSession(ctx, x, o)
	}()
	defer func() {
		cancel()            // stops X's post-game waiter
		<-sessionDone       // the game itself
		srv.sessions.Wait() // the post-game waiter
		o.wait()
	}()

	// O's client: write moves (each earns a not_your_turn reply), never read.
	go func() {
		enc := protocol.NewEncoder(oClient)
		for range 3 * outCap {
			if enc.Encode(protocol.NewMove(0)) != nil {
				return // server hung up on us, as expected
			}
		}
	}()

	xc.expect(protocol.TypeMatchStart)
	xc.expect(protocol.TypeState)
	expectGameOver(t, xc, protocol.ResultWin, protocol.ReasonOpponentLeft, ".........")
	if err := o.Err(); err != errSlow {
		t.Fatalf("O closed with %v, want errSlow", err)
	}
}

// TestRow12FloodWhileQueued checks that a queued client spamming messages
// (nobody reads them while it waits) is disconnected.
//
// Example:
//
//	ann waits, then sends 100 moves at once → ann closed
func TestRow12FloodWhileQueued(t *testing.T) {
	c := dial(t, startServer(t, testConfig()).addr)
	c.hello("ann")
	c.expect(protocol.TypeWaiting)

	burst := strings.Repeat(`{"type":"move","cell":0}`+"\n", 100)
	_, _ = c.conn.Write([]byte(burst)) // may fail once the server hangs up
	c.expectClosed()
}
