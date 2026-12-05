package server

import (
	"strings"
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
