package server

import (
	"context"

	"github.com/cuzup/tiktactoe/internal/protocol"
)

// Matchmaker pairs waiting players, first come first served. Exactly one
// goroutine (Run) owns the queue, and everyone else talks to it through
// channels, so the queue needs no mutex.
type Matchmaker struct {
	join    chan *Player
	stopped chan struct{} // closed when Run returns

	// start is called with each new pair. The server passes a function
	// that starts a game; tests pass one that just records the pair.
	start func(ctx context.Context, a, b *Player)

	queue []*Player // only touched by the Run goroutine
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
		stopped: make(chan struct{}),
		start:   start,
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

// Run is the matchmaker's goroutine: it handles joins until ctx is
// cancelled, then tells everyone still waiting that the server is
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
		case <-ctx.Done():
			m.shutdown()
			return
		}
	}
}

// onJoin pairs p with the player who has waited longest, or queues p and
// tells it to wait. Only Run calls it (tests may call it directly instead
// of starting Run).
//
// Example:
//
//	queue []    + P1 joins → queue [P1], P1 gets waiting
//	queue [P1]  + P2 joins → queue [],   start(P1, P2)
func (m *Matchmaker) onJoin(ctx context.Context, p *Player) {
	if len(m.queue) > 0 {
		a := m.queue[0]
		m.queue = m.queue[1:]
		m.start(ctx, a, p)
		return
	}
	m.queue = append(m.queue, p)
	p.Send(protocol.NewWaiting())
}

// shutdown tells every queued player the server is stopping and closes
// them.
//
// Example:
//
//	queue [P5] → P5 gets game_over{reason: shutdown}, then is closed
func (m *Matchmaker) shutdown() {
	for _, p := range m.queue {
		p.Send(protocol.NewGameOver("", protocol.ReasonShutdown, ""))
		p.Close(errShutdown)
	}
	m.queue = nil
}
