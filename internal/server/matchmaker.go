package server

import (
	"container/list"
	"context"
	"sync/atomic"

	"github.com/cuzup/tiktactoe/internal/protocol"
)

// Matchmaker pairs waiting players, first come first served. Exactly one
// goroutine (Run) owns the queue, and everyone else talks to it through
// channels, so the queue needs no mutex.
//
// A player who disconnects while queued must never be paired. Two things
// guard against that:
//  1. Eager removal: while queued, the player's onClose hook sends it on
//     leave, and Run removes it from the queue.
//  2. A last check when popping: the hook might not have been handled yet,
//     so a popped player that is already closed is skipped.
type Matchmaker struct {
	join    chan *Player
	leave   chan *Player
	stopped chan struct{} // closed when Run returns

	// start is called with each new pair. The server passes a function
	// that starts a game; tests pass one that just records the pair.
	start func(ctx context.Context, a, b *Player)

	// Only the Run goroutine touches these two.
	queue *list.List               // FIFO of *Player
	index map[uint64]*list.Element // player ID → its place in queue

	waiting atomic.Int64 // queue length, readable from any goroutine
}

// newMatchmaker creates a matchmaker that hands each pair to start.
//
// Example:
//
//	mm := newMatchmaker(func(ctx context.Context, a, b *Player) {
//		go runGame(ctx, a, b)
//	})
//	go mm.Run(ctx)
func newMatchmaker(start func(ctx context.Context, a, b *Player)) *Matchmaker {
	return &Matchmaker{
		join:    make(chan *Player),
		leave:   make(chan *Player),
		stopped: make(chan struct{}),
		start:   start,
		queue:   list.New(),
		index:   make(map[uint64]*list.Element),
	}
}

// Join puts p in the queue. It returns false if the matchmaker has
// stopped (the server is shutting down); the caller then still owns p.
//
// Example:
//
//	if !mm.Join(p) {
//		p.Close(errShutdown)
//	}
func (m *Matchmaker) Join(p *Player) bool {
	select {
	case m.join <- p:
		return true
	case <-m.stopped:
		return false
	}
}

// Waiting returns how many players are queued right now. Safe to call
// from any goroutine.
//
// Example:
//
//	mm.Waiting() // 1 when a single player is waiting for an opponent
func (m *Matchmaker) Waiting() int { return int(m.waiting.Load()) }

// Run is the matchmaker's goroutine: it handles joins and leaves until
// ctx is cancelled, then tells everyone still waiting that the server is
// stopping.
//
// Example:
//
//	go mm.Run(ctx) // exactly one per server
func (m *Matchmaker) Run(ctx context.Context) {
	defer close(m.stopped)
	for {
		select {
		case p := <-m.join:
			m.onJoin(ctx, p)
		case p := <-m.leave:
			m.onLeave(p)
		case <-ctx.Done():
			m.shutdown()
			return
		}
	}
}

// onJoin pairs p with the player who has waited longest and is still
// connected, or queues p and tells it to wait. Only Run calls it (tests
// may call it directly instead of starting Run).
//
// Example:
//
//	queue []        + P1 joins → queue [P1], P1 gets waiting
//	queue [P1]      + P2 joins → queue [],   start(P1, P2)
//	queue [P3 dead] + P4 joins → P3 skipped, queue [P4], P4 gets waiting
func (m *Matchmaker) onJoin(ctx context.Context, p *Player) {
	if !p.alive() {
		return
	}
	for m.queue.Len() > 0 {
		q := m.remove(m.queue.Front())
		if q.alive() {
			m.start(ctx, q, p)
			return
		}
	}

	// No partner: wait. Send before setting the hook, because a full send
	// buffer makes Send call Close, and the hook must never run on this
	// goroutine (it would wait on m.leave, which only we read: deadlock).
	if !p.Send(protocol.NewWaiting()) {
		return
	}
	e := m.queue.PushBack(p)
	m.index[p.ID] = e
	m.waiting.Store(int64(m.queue.Len()))
	p.setOnClose(func(p *Player) {
		select {
		case m.leave <- p:
		case <-m.stopped:
		}
	})
	if !p.alive() { // closed before the hook was in place
		m.remove(e)
	}
}

// onLeave removes a player who disconnected while queued. It does nothing
// if the player isn't queued any more (already paired or removed).
//
// Example:
//
//	queue [P1 P2], P1 disconnects → queue [P2]
func (m *Matchmaker) onLeave(p *Player) {
	if e, ok := m.index[p.ID]; ok && e.Value.(*Player) == p {
		m.remove(e)
	}
}

// remove takes a player out of the queue and the index and clears its
// hook, so a later disconnect doesn't send a stale leave.
//
// Example:
//
//	q := m.remove(m.queue.Front()) // q is no longer queued
func (m *Matchmaker) remove(e *list.Element) *Player {
	p := m.queue.Remove(e).(*Player)
	delete(m.index, p.ID)
	m.waiting.Store(int64(m.queue.Len()))
	p.setOnClose(nil)
	return p
}

// shutdown tells every queued player the server is stopping and closes
// them.
//
// Example:
//
//	queue [P5] → P5 gets game_over{reason: shutdown}, then is closed
func (m *Matchmaker) shutdown() {
	for m.queue.Len() > 0 {
		p := m.remove(m.queue.Front()) // clears the hook before Close
		p.Send(protocol.NewGameOver("", protocol.ReasonShutdown, ""))
		p.Close(errShutdown)
	}
}
