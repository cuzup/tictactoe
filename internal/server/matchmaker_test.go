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
	if len(mm.queue) != 1 || mm.queue[0].ID != 5 {
		t.Fatalf("queue = %v, want only player 5", ids(mm.queue))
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

// ids lists player IDs, for readable failure messages.
//
// Example:
//
//	ids([]*Player{p1, p5}) // [1 5]
func ids(ps []*Player) []uint64 {
	out := make([]uint64, len(ps))
	for i, p := range ps {
		out[i] = p.ID
	}
	return out
}
