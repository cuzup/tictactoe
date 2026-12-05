package server

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cuzup/tiktactoe/internal/protocol"
)

// loadClients is how many simultaneous clients the load test runs.
const loadClients = 100

// playRandom plays one whole game as a simple bot: on its turn it picks a
// random free cell. It returns the game_over message. It reports problems
// as errors instead of failing the test, because it runs on its own
// goroutine and t.Fatal may only be called from the test's goroutine.
//
// Example:
//
//	over, err := c.playRandom("bot-7") // over.Result is win, lose or draw
func (c *testClient) playRandom(name string) (protocol.Msg, error) {
	recv := func() (protocol.Msg, error) {
		select {
		case m, ok := <-c.msgs:
			if !ok {
				return m, errors.New("connection closed")
			}
			return m, nil
		case <-time.After(10 * time.Second):
			return protocol.Msg{}, errors.New("timed out waiting for the server")
		}
	}

	if err := c.enc.Encode(protocol.NewHello(name)); err != nil {
		return protocol.Msg{}, err
	}
	var me string
	for {
		m, err := recv()
		if err != nil {
			return m, err
		}
		switch m.Type {
		case protocol.TypeWelcome, protocol.TypeWaiting:
		case protocol.TypeMatchStart:
			me = m.You
		case protocol.TypeState:
			if m.Turn != me {
				continue
			}
			free := freeCells(m.Board)
			if len(free) == 0 {
				return m, fmt.Errorf("my turn on a full board %q", m.Board)
			}
			if err := c.enc.Encode(protocol.NewMove(free[rand.IntN(len(free))])); err != nil {
				return m, err
			}
		case protocol.TypeGameOver:
			return m, nil
		default:
			return m, fmt.Errorf("unexpected %+v", m)
		}
	}
}

// freeCells lists the empty cells of a 9-character board string.
//
// Example:
//
//	freeCells("X.O.X....") // [1 3 5 6 7 8]
func freeCells(board string) []int {
	var free []int
	for i := range len(board) {
		if board[i] == '.' {
			free = append(free, i)
		}
	}
	return free
}

// TestLoad100Clients connects 100 clients at once, each playing one random
// game, and checks the totals add up: 50 games, 100 game_over messages,
// as many wins as losses, and draws in pairs.
//
// Example:
//
//	100 bots → games_total 50; e.g. 41 win + 41 lose + 18 draw
func TestLoad100Clients(t *testing.T) {
	ts := startServer(t, testConfig())

	clients := make([]*testClient, loadClients)
	for i := range clients {
		clients[i] = dial(t, ts.addr)
	}

	start := time.Now()
	results := make(chan protocol.Msg, loadClients)
	errs := make(chan error, loadClients)
	var wg sync.WaitGroup
	for i, c := range clients {
		wg.Add(1)
		go func() {
			defer wg.Done()
			over, err := c.playRandom(fmt.Sprintf("bot-%d", i))
			if err != nil {
				errs <- fmt.Errorf("bot-%d: %w", i, err)
				return
			}
			results <- over
			c.close()
		}()
	}
	wg.Wait()
	close(results)
	close(errs)

	for err := range errs {
		t.Error(err)
	}
	count := map[protocol.Result]int{}
	for m := range results {
		if m.Reason != protocol.ReasonLine && m.Reason != protocol.ReasonDraw {
			t.Errorf("game ended by %q, want line or draw", m.Reason)
		}
		if strings.Count(m.Board, ".") == 9 {
			t.Errorf("game ended with an empty board")
		}
		count[m.Result]++
	}

	total := count[protocol.ResultWin] + count[protocol.ResultLose] + count[protocol.ResultDraw]
	switch {
	case total != loadClients:
		t.Errorf("%d game_over messages, want %d", total, loadClients)
	case count[protocol.ResultWin] != count[protocol.ResultLose]:
		t.Errorf("%d wins but %d losses, want equal", count[protocol.ResultWin], count[protocol.ResultLose])
	case count[protocol.ResultDraw]%2 != 0:
		t.Errorf("%d draws, want an even number", count[protocol.ResultDraw])
	}
	if got := ts.Stats().GamesTotal; got != loadClients/2 {
		t.Errorf("games_total = %d, want %d", got, loadClients/2)
	}
	t.Logf("%d clients, %d games in %v: %d win, %d lose, %d draw",
		loadClients, loadClients/2, time.Since(start).Round(time.Millisecond),
		count[protocol.ResultWin], count[protocol.ResultLose], count[protocol.ResultDraw])
}
