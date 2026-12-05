package server

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/cuzup/tiktactoe/internal/protocol"
)

// pairRecorder is a fake "start a game" function for matchmaker tests: it
// just remembers which players were paired, as [2]uint64 IDs.
type pairRecorder struct {
	pairs chan [2]uint64
}

// newPairRecorder makes a recorder with room for 50 pairs.
//
// Example:
//
//	rec := newPairRecorder()
//	mm := newMatchmaker(rec.start)
func newPairRecorder() *pairRecorder {
	return &pairRecorder{pairs: make(chan [2]uint64, 50)}
}

// start records the pair instead of starting a game.
//
// Example:
//
//	rec.start(ctx, p1, p2) // rec.pairs receives {1, 2}
func (r *pairRecorder) start(_ context.Context, a, b *Player) {
	r.pairs <- [2]uint64{a.ID, b.ID}
}

// collect reads exactly n pairs, failing if they don't come in time.
//
// Example:
//
//	rec.collect(t, 2) // [[1 2] [3 4]]
func (r *pairRecorder) collect(t *testing.T, n int) [][2]uint64 {
	t.Helper()
	var got [][2]uint64
	for range n {
		select {
		case p := <-r.pairs:
			got = append(got, p)
		case <-time.After(testTimeout):
			t.Fatalf("got %d pairs %v, want %d", len(got), got, n)
		}
	}
	return got
}

// TestMatchmakerPairsInOrder joins 5 players one by one and checks they
// are paired first come first served, with the odd one out waiting.
//
// Example:
//
//	P1..P5 join → pairs (1,2), (3,4); P5 waiting
func TestMatchmakerPairsInOrder(t *testing.T) {
	rec := newPairRecorder()
	mm := newMatchmaker(rec.start)
	defer close(mm.stopped) // no Run here: release queued players' hooks at the end
	ctx := context.Background()

	var clients []*testClient
	for id := range uint64(5) {
		p, c := pipePlayer(t, id+1)
		clients = append(clients, c)
		mm.onJoin(ctx, p) // call directly: no goroutine, fully predictable
	}

	got := rec.collect(t, 2)
	if want := [][2]uint64{{1, 2}, {3, 4}}; !slices.Equal(got, want) {
		t.Fatalf("pairs = %v, want %v", got, want)
	}
	if got := queuedIDs(mm); !slices.Equal(got, []uint64{5}) {
		t.Fatalf("queue = %v, want [5]", got)
	}
	// Whoever arrived first and had to wait was told so.
	for _, i := range []int{0, 2, 4} {
		clients[i].expect(protocol.TypeWaiting)
	}
}

// TestMatchmakerRunAndShutdown runs the real goroutine: three players
// join, two are paired, and on shutdown the third is told and closed.
//
// Example:
//
//	P1, P2, P3 join → pair (1,2); cancel → P3 gets game_over{shutdown}
func TestMatchmakerRunAndShutdown(t *testing.T) {
	rec := newPairRecorder()
	mm := newMatchmaker(rec.start)
	ctx, cancel := context.WithCancel(context.Background())
	go mm.Run(ctx)

	p1, _ := pipePlayer(t, 1)
	p2, _ := pipePlayer(t, 2)
	p3, c3 := pipePlayer(t, 3)
	for _, p := range []*Player{p1, p2, p3} {
		if !mm.Join(p) {
			t.Fatalf("Join(%d) = false while running", p.ID)
		}
	}
	if got := rec.collect(t, 1); got[0] != [2]uint64{1, 2} {
		t.Fatalf("pair = %v, want [1 2]", got[0])
	}
	c3.expect(protocol.TypeWaiting)

	cancel()
	if m := c3.expect(protocol.TypeGameOver); m.Reason != protocol.ReasonShutdown {
		t.Fatalf("game_over reason = %q, want shutdown", m.Reason)
	}
	c3.expectClosed()

	<-mm.stopped
	p4, _ := pipePlayer(t, 4)
	if mm.Join(p4) {
		t.Fatal("Join after shutdown = true, want false")
	}
}

// queuedIDs lists the IDs in the queue, front first. Only safe when Run
// isn't running (tests that call onJoin directly).
//
// Example:
//
//	queuedIDs(mm) // [5]
func queuedIDs(m *Matchmaker) []uint64 {
	var out []uint64
	for e := m.queue.Front(); e != nil; e = e.Next() {
		out = append(out, e.Value.(*Player).ID)
	}
	return out
}

// waitFor polls cond until it's true, failing the test after testTimeout.
// Used when the thing to wait for happens on another goroutine and has no
// channel to wait on.
//
// Example:
//
//	waitFor(t, func() bool { return mm.Waiting() == 0 })
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(testTimeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(time.Millisecond)
	}
}

// TestMatchmakerRemovesDisconnected checks the eager path: a queued player
// who hangs up is removed, so the next two players pair with each other.
//
// Example:
//
//	P1 waits, P1 disconnects → queue []; P2, P3 join → pair (2,3)
func TestMatchmakerRemovesDisconnected(t *testing.T) {
	rec := newPairRecorder()
	mm := newMatchmaker(rec.start)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go mm.Run(ctx)

	p1, c1 := pipePlayer(t, 1)
	mm.Join(p1)
	c1.expect(protocol.TypeWaiting)

	c1.close()
	waitFor(t, func() bool { return mm.Waiting() == 0 })

	p2, _ := pipePlayer(t, 2)
	p3, _ := pipePlayer(t, 3)
	mm.Join(p2)
	mm.Join(p3)
	if got := rec.collect(t, 1); got[0] != [2]uint64{2, 3} {
		t.Fatalf("pair = %v, want [2 3]", got[0])
	}
}

// TestMatchmakerSkipsDeadOnPop checks the safety net: if a queued player
// closed but its leave hasn't been handled yet, it's skipped when popped.
// We simulate "not handled yet" by clearing the hook before closing.
//
// Example:
//
//	queue [P1 closed, no leave sent]; P2 joins → P1 skipped, P2 waits
//	P3 joins → pair (2,3)
func TestMatchmakerSkipsDeadOnPop(t *testing.T) {
	rec := newPairRecorder()
	mm := newMatchmaker(rec.start)
	defer close(mm.stopped) // no Run here: release queued players' hooks at the end
	ctx := context.Background()

	p1, _ := pipePlayer(t, 1)
	mm.onJoin(ctx, p1)
	p1.setOnClose(nil) // pretend the leave is still on its way
	p1.Close(nil)

	p2, c2 := pipePlayer(t, 2)
	mm.onJoin(ctx, p2)
	c2.expect(protocol.TypeWaiting)
	if got := queuedIDs(mm); !slices.Equal(got, []uint64{2}) {
		t.Fatalf("queue = %v, want [2]", got)
	}

	p3, _ := pipePlayer(t, 3)
	mm.onJoin(ctx, p3)
	if got := rec.collect(t, 1); got[0] != [2]uint64{2, 3} {
		t.Fatalf("pair = %v, want [2 3]", got[0])
	}
}

// TestMatchmakerIgnoresClosedJoiner checks that a player who is already
// closed when its join arrives is simply dropped.
//
// Example:
//
//	P1 closed, then joins → queue []
func TestMatchmakerIgnoresClosedJoiner(t *testing.T) {
	mm := newMatchmaker(newPairRecorder().start)
	defer close(mm.stopped) // no Run here: release queued players' hooks at the end
	p1, _ := pipePlayer(t, 1)
	p1.Close(nil)
	mm.onJoin(context.Background(), p1)
	if mm.Waiting() != 0 || mm.queue.Len() != 0 {
		t.Fatalf("queue = %v, want empty", queuedIDs(mm))
	}
}

// TestMatchmakerStaleLeave checks that a leave for a player who isn't
// queued (already paired) changes nothing.
//
// Example:
//
//	queue [P2]; leave(P1) → queue still [P2]
func TestMatchmakerStaleLeave(t *testing.T) {
	mm := newMatchmaker(newPairRecorder().start)
	defer close(mm.stopped) // no Run here: release queued players' hooks at the end
	p1, _ := pipePlayer(t, 1)
	p2, _ := pipePlayer(t, 2)
	mm.onJoin(context.Background(), p2)
	mm.onLeave(p1)
	if got := queuedIDs(mm); !slices.Equal(got, []uint64{2}) {
		t.Fatalf("queue = %v, want [2]", got)
	}
}
