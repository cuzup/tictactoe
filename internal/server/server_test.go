package server

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cuzup/tiktactoe/internal/protocol"
)

// TestHandshakeWelcome checks that a good hello gets welcome, and that
// each connection gets its own player ID.
//
// Example:
//
//	ann: hello → welcome{player_id:1}
//	bob: hello → welcome{player_id:2}
func TestHandshakeWelcome(t *testing.T) {
	addr := startServer(t, testConfig()).addr
	a, b := dial(t, addr), dial(t, addr)

	idA, idB := a.hello("ann"), b.hello("bob")
	if idA == 0 || idB == 0 || idA == idB {
		t.Fatalf("player IDs %d and %d, want two different non-zero IDs", idA, idB)
	}
}

// TestHandshakeWrongFirstMessage checks that sending anything before
// hello gets handshake_required and a closed connection.
//
// Example:
//
//	move{cell:4} as first message → error{handshake_required}, closed
func TestHandshakeWrongFirstMessage(t *testing.T) {
	c := dial(t, startServer(t, testConfig()).addr)
	c.send(protocol.NewMove(4))
	c.expectError(protocol.CodeHandshakeRequired)
	c.expectClosed()
}

// TestHandshakeBadVersion checks that a hello with another protocol
// version is refused.
//
// Example:
//
//	hello{version:2} → error{bad_version}, closed
func TestHandshakeBadVersion(t *testing.T) {
	c := dial(t, startServer(t, testConfig()).addr)
	c.send(protocol.Msg{Type: protocol.TypeHello, Name: "ann", Version: 2})
	c.expectError(protocol.CodeBadVersion)
	c.expectClosed()
}

// TestHandshakeTimeout checks that a client which connects but never says
// hello is dropped after HandshakeTimeout.
//
// Example:
//
//	HandshakeTimeout 100ms, client silent → error{handshake_required}, closed
func TestHandshakeTimeout(t *testing.T) {
	cfg := testConfig()
	cfg.HandshakeTimeout = 100 * time.Millisecond
	c := dial(t, startServer(t, cfg).addr)

	start := time.Now()
	c.expectError(protocol.CodeHandshakeRequired)
	c.expectClosed()
	if waited := time.Since(start); waited < 80*time.Millisecond {
		t.Fatalf("closed after %v, want about 100ms", waited)
	}
}

// TestHandshakeBadJSON checks that garbage before hello gets bad_message
// and a closed connection.
//
// Example:
//
//	"hi there\n" → error{bad_message}, closed
func TestHandshakeBadJSON(t *testing.T) {
	c := dial(t, startServer(t, testConfig()).addr)
	c.sendRaw("hi there\n")
	c.expectError(protocol.CodeBadMessage)
	c.expectClosed()
}

// TestMatchmakingOverNetwork checks the whole path from connect to
// match_start with real TCP clients, and that a third player waits.
//
// Example:
//
//	ann, bob connect → both get match_start (one X, one O)
//	cid connects     → waiting
func TestMatchmakingOverNetwork(t *testing.T) {
	addr := startServer(t, testConfig()).addr
	pairUp(t, addr)

	c := dial(t, addr)
	c.hello("cid")
	c.expect(protocol.TypeWaiting)
}

// TestRandomMarks checks that X isn't always given to the player who
// waited: over 20 games, both arrangements should show up.
//
// Example:
//
//	game 1: ann X, bob O; game 2: ann O, bob X; ...
func TestRandomMarks(t *testing.T) {
	addr := startServer(t, testConfig()).addr
	firstIsX := map[bool]bool{}
	for range 20 {
		x, o := pairUp(t, addr) // pairUp's first client is always "ann"
		firstIsX[x.name == "ann"] = true
		x.close()
		o.close()
	}
	if len(firstIsX) != 2 {
		t.Fatalf("over 20 games the waiting player was always X=%v", firstIsX)
	}
}

// TestCleanName checks how client-chosen names are tidied up.
//
// Example:
//
//	"  ann  " → "ann", "" → "player-7"
func TestCleanName(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"ann", "ann"},
		{"  ann  ", "ann"},
		{"", "player-7"},
		{"   ", "player-7"},
		{"a\x1b[31mb", "a[31mb"},
		{"line\nbreak", "linebreak"},
		{strings.Repeat("é", 40), strings.Repeat("é", maxNameLen)},
	}
	for _, tt := range tests {
		if got := cleanName(tt.in, 7); got != tt.want {
			t.Errorf("cleanName(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// TestRegisterFlags checks flags write into the Config and that settings
// not on the command line keep their defaults.
//
// Example:
//
//	-turn-timeout 5s -addr :9000 → TurnTimeout 5s, Addr ":9000", rest default
func TestRegisterFlags(t *testing.T) {
	cfg := DefaultConfig()
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	cfg.RegisterFlags(fs)
	if err := fs.Parse([]string{"-turn-timeout", "5s", "-addr", ":9000"}); err != nil {
		t.Fatal(err)
	}
	want := DefaultConfig()
	want.TurnTimeout = 5 * time.Second
	want.Addr = ":9000"
	if cfg != want {
		t.Fatalf("cfg = %+v\nwant  %+v", cfg, want)
	}
}

// TestWithDefaults checks zero settings are filled in and set ones kept.
//
// Example:
//
//	Config{TurnTimeout: 1s}.withDefaults() → TurnTimeout 1s, Addr ":7777", ...
func TestWithDefaults(t *testing.T) {
	got := Config{TurnTimeout: time.Second}.withDefaults()
	want := DefaultConfig()
	want.TurnTimeout = time.Second
	want.StatsInterval = 0 // 0 means "off", so it's not replaced
	want.WSAddr = ""       // likewise "" means no WebSocket listener
	want.WSOrigins = ""
	if got != want {
		t.Fatalf("withDefaults = %+v\nwant %+v", got, want)
	}
}

// TestGameLogLine checks the server writes one summary line per game.
//
// Example:
//
//	msg="game over" game=1 x=... o=... winner=X reason=line moves=5
func TestGameLogLine(t *testing.T) {
	var buf syncBuffer
	addr := startServerLog(t, testConfig(), slog.New(slog.NewTextHandler(&buf, nil))).addr
	x, o := startGame(t, addr)
	finishQuickGame(t, x, o)

	waitFor(t, func() bool { return strings.Contains(buf.String(), `msg="game over"`) })
	for _, want := range []string{"game=1", "winner=X", "reason=line", "moves=5", "x=" + x.name, "o=" + o.name} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("log has no %q:\n%s", want, buf.String())
		}
	}
}

// TestServerFull checks connections over MaxConns are turned away, and
// that a slot frees up when someone leaves.
//
// Example:
//
//	MaxConns 2: ann, bob connect; cid → error{server_full}, closed
//	ann leaves; dan connects fine
func TestServerFull(t *testing.T) {
	cfg := testConfig()
	cfg.MaxConns = 2
	ts := startServer(t, cfg)

	a := dial(t, ts.addr)
	a.hello("ann")
	b := dial(t, ts.addr)
	b.hello("bob")

	c := dial(t, ts.addr)
	c.expectError(protocol.CodeServerFull)
	c.expectClosed()

	a.close()
	waitFor(t, func() bool { return ts.Stats().Connected < 2 })
	d := dial(t, ts.addr)
	d.hello("dan")
}

// TestNextBackoff checks the accept retry delays double up to a cap.
//
// Example:
//
//	0 → 5ms → 10ms → ... → 1s → 1s
func TestNextBackoff(t *testing.T) {
	d := time.Duration(0)
	var got []time.Duration
	for range 10 {
		d = nextBackoff(d)
		got = append(got, d)
	}
	ms := time.Millisecond
	want := []time.Duration{5 * ms, 10 * ms, 20 * ms, 40 * ms, 80 * ms, 160 * ms, 320 * ms, 640 * ms, time.Second, time.Second}
	if !slices.Equal(got, want) {
		t.Fatalf("delays = %v, want %v", got, want)
	}
}

// flakyListener fails its first `fails` Accept calls, like a server that
// briefly ran out of file descriptors, then works normally.
type flakyListener struct {
	*pipeListener
	fails atomic.Int32
}

// Accept fails while fails > 0, then behaves like pipeListener.Accept.
//
// Example:
//
//	ln.fails.Store(3) // Accept fails 3 times, then works
func (l *flakyListener) Accept() (net.Conn, error) {
	if l.fails.Add(-1) >= 0 {
		return nil, errors.New("accept: too many open files")
	}
	return l.pipeListener.Accept()
}

// TestAcceptBackoff checks the server survives Accept errors: it logs
// each one, waits, retries, and then serves clients normally.
//
// Example:
//
//	Accept fails 3 times → 3 "accept failed" log lines, then hello → welcome
func TestAcceptBackoff(t *testing.T) {
	var buf syncBuffer
	srv := New(testConfig(), slog.New(slog.NewTextHandler(&buf, nil)))
	ln := &flakyListener{pipeListener: newPipeListener()}
	ln.fails.Store(3)

	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ctx, ln) }()
	defer func() {
		cancel()
		if err := <-served; err != nil {
			t.Errorf("Serve returned %v", err)
		}
	}()

	c := wrapClient(t, ln.dial())
	c.hello("ann")
	if n := strings.Count(buf.String(), "accept failed"); n != 3 {
		t.Fatalf("logged %d accept failures, want 3:\n%s", n, buf.String())
	}
}

// TestStats checks the counters with one game running and one player
// waiting, and that the periodic stats line is logged.
//
// Example:
//
//	ann vs bob playing, cid waiting → {Connected:3 Waiting:1 GamesActive:1 GamesTotal:1}
func TestStats(t *testing.T) {
	var buf syncBuffer
	cfg := testConfig()
	cfg.StatsInterval = 20 * time.Millisecond
	ts := startServerLog(t, cfg, slog.New(slog.NewTextHandler(&buf, nil)))

	startGame(t, ts.addr)
	c := dial(t, ts.addr)
	c.hello("cid")
	c.expect(protocol.TypeWaiting)

	// The matchmaker sends "waiting" just before it updates its counter,
	// so give the counters a moment to settle instead of reading once.
	want := Stats{Connected: 3, Waiting: 1, GamesActive: 1, GamesTotal: 1}
	waitFor(t, func() bool { return ts.Stats() == want })
	waitFor(t, func() bool {
		return strings.Contains(buf.String(), "msg=stats connected=3 waiting=1 games_active=1 games_total=1")
	})
}
