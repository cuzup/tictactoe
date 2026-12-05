package client

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"go.uber.org/goleak"

	"github.com/cuzup/tiktactoe/internal/server"
)

// TestMain fails the package if any test leaves a goroutine running.
//
// Example:
//
//	go test ./internal/client // "found unexpected goroutines" on a leak
func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

// startServer runs the real game server in-process on a free port and
// returns its address and a function that stops it. Only tests import
// the server package; the client itself talks to it over the network.
//
// Example:
//
//	addr, stop := startServer(t, server.DefaultConfig())
//	defer stop()
func startServer(t *testing.T, cfg server.Config) (string, func() error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg.StatsInterval = 0
	srv := server.New(cfg, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ctx, ln) }()

	var once sync.Once
	var serveErr error
	stop := func() error {
		once.Do(func() {
			cancel()
			serveErr = <-served
		})
		return serveErr
	}
	t.Cleanup(func() { stop() })
	return ln.Addr().String(), stop
}

// runBots starts n bots at once and waits for all of them.
//
// Example:
//
//	sums, errs := runBots(ctx, addr, 10, Options{Games: 3})
func runBots(ctx context.Context, addr string, n int, base Options) ([]Summary, []error) {
	sums := make([]Summary, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			opts := base
			opts.Addr = addr
			opts.Name = fmt.Sprintf("bot-%d", i+1)
			sums[i], errs[i] = Play(ctx, opts)
		}()
	}
	wg.Wait()
	return sums, errs
}

// TestBotsPlayEachOther runs 10 bots for 3 games each against the real
// server and checks every game is accounted for on both sides.
//
// Example:
//
//	10 bots × 3 games → 30 results; wins == losses; draws even; no errors
func TestBotsPlayEachOther(t *testing.T) {
	for _, random := range []bool{false, true} {
		t.Run(fmt.Sprintf("random=%v", random), func(t *testing.T) {
			addr, _ := startServer(t, server.DefaultConfig())
			sums, errs := runBots(context.Background(), addr, 10, Options{Games: 3, Random: random})

			var total Summary
			for i, s := range sums {
				if errs[i] != nil {
					t.Errorf("%s: %v", s.Name, errs[i])
				}
				if s.Games != 3 {
					t.Errorf("%s played %d games, want 3", s.Name, s.Games)
				}
				if s.BadMoves != 0 {
					t.Errorf("%s made %d rejected moves", s.Name, s.BadMoves)
				}
				total.Wins += s.Wins
				total.Losses += s.Losses
				total.Draws += s.Draws
			}
			if total.Wins != total.Losses || total.Draws%2 != 0 || total.Wins+total.Losses+total.Draws != 30 {
				t.Fatalf("totals %d win / %d loss / %d draw don't add up", total.Wins, total.Losses, total.Draws)
			}
			if !random && total.Draws != 30 {
				t.Errorf("strategy bots: %d draws, want all 30", total.Draws)
			}
		})
	}
}

// TestPlayCancel checks a bot that's waiting for an opponent stops
// promptly when its context is cancelled, reporting the cancellation.
//
// Example:
//
//	one lonely bot, ctx cancelled after 50ms → context.Canceled
func TestPlayCancel(t *testing.T) {
	addr, _ := startServer(t, server.DefaultConfig())
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)

	_, err := Play(ctx, Options{Addr: addr, Name: "alone", Games: 1})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// TestPlayServerShutdown checks a bot notices the server stopping.
//
// Example:
//
//	bot waiting, server stops → ErrServerShutdown
func TestPlayServerShutdown(t *testing.T) {
	addr, stop := startServer(t, server.DefaultConfig())
	done := make(chan error, 1)
	go func() {
		_, err := Play(context.Background(), Options{Addr: addr, Name: "alone", Games: 1})
		done <- err
	}()
	time.Sleep(50 * time.Millisecond) // let it reach the waiting room
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, ErrServerShutdown) {
		t.Fatalf("err = %v, want ErrServerShutdown", err)
	}
}

// TestPlayServerFull checks a bot turned away at the door gets
// ErrServerFull.
//
// Example:
//
//	MaxConns 1, one bot waiting → a second bot gets ErrServerFull
func TestPlayServerFull(t *testing.T) {
	cfg := server.DefaultConfig()
	cfg.MaxConns = 1
	addr, _ := startServer(t, cfg)

	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() {
		_, err := Play(ctx, Options{Addr: addr, Name: "first", Games: 1})
		first <- err
	}()
	time.Sleep(50 * time.Millisecond)

	_, err := Play(context.Background(), Options{Addr: addr, Name: "second", Games: 1})
	cancel()
	<-first
	if !errors.Is(err, ErrServerFull) {
		t.Fatalf("err = %v, want ErrServerFull", err)
	}
}

// TestPlayNoServer checks a dial failure is returned as is.
//
// Example:
//
//	nothing listening on the port → "connection refused"
func TestPlayNoServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close() // now nothing listens there

	if _, err := Play(context.Background(), Options{Addr: addr, Name: "x", Games: 1}); err == nil {
		t.Fatal("Play with no server: nil error")
	}
}

// TestPlayDelay checks Delay slows each move down.
//
// Example:
//
//	2 bots, Delay 20ms, ≥3 moves each game → the game takes ≥ 60ms
func TestPlayDelay(t *testing.T) {
	addr, _ := startServer(t, server.DefaultConfig())
	start := time.Now()
	sums, errs := runBots(context.Background(), addr, 2, Options{Games: 1, Delay: 20 * time.Millisecond})
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	moves := sums[0].MovesSent + sums[1].MovesSent
	if took, atLeast := time.Since(start), time.Duration(moves)*20*time.Millisecond; took < atLeast {
		t.Fatalf("%d moves took %v, want at least %v", moves, took, atLeast)
	}
}

// TestSummaryString checks the one-line report.
//
// Example:
//
//	{Name: bot-3, Games: 3, Wins: 1, Losses: 1, Draws: 1} → "bot-3: 3 games, 1 win, 1 loss, 1 draw"
func TestSummaryString(t *testing.T) {
	s := Summary{Name: "bot-3", Games: 3, Wins: 1, Losses: 1, Draws: 1}
	if got, want := s.String(), "bot-3: 3 games, 1 win, 1 loss, 1 draw"; got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
}
