package main

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/cuzup/tiktactoe/internal/server"
)

// startServer runs the real game server in-process on a free port, and
// stops it when the test ends.
//
// Example:
//
//	addr := startServer(t) // "127.0.0.1:43127"
func startServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := server.DefaultConfig()
	cfg.StatsInterval = 0
	srv := server.New(cfg, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		<-served
	})
	return ln.Addr().String()
}

// runCmd calls run with the given arguments and returns the exit code and
// what was printed.
//
// Example:
//
//	code, out, errOut := runCmd(t, ctx, "-n", "2")
func runCmd(t *testing.T, ctx context.Context, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(ctx, args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

// TestRun100Clients runs the requirement literally: 100 bot clients at
// once against the server, 2 games each.
//
// Example:
//
//	-n 100 -games 2 -random -quiet → "clients=100 done=100 ... failed=0 results=200"
func TestRun100Clients(t *testing.T) {
	addr := startServer(t)
	code, out, _ := runCmd(t, context.Background(), "-addr", addr, "-n", "100", "-games", "2", "-random", "-quiet")
	if code != exitOK {
		t.Fatalf("exit code %d, output:\n%s", code, out)
	}
	for _, want := range []string{"clients=100 ", "done=100 ", "failed=0 ", "results=200 "} {
		if !strings.Contains(out, want) {
			t.Errorf("output has no %q:\n%s", want, out)
		}
	}
	if lines := strings.Count(out, "\n"); lines != 1 {
		t.Errorf("-quiet printed %d lines, want 1:\n%s", lines, out)
	}
}

// TestRunPrintsEachBot checks that without -quiet every bot gets a line,
// and bots are numbered.
//
// Example:
//
//	-n 2 -name ann → "ann-1: 1 games, ..." and "ann-2: 1 games, ..."
func TestRunPrintsEachBot(t *testing.T) {
	addr := startServer(t)
	code, out, _ := runCmd(t, context.Background(), "-addr", addr, "-n", "2", "-name", "ann")
	if code != exitOK {
		t.Fatalf("exit code %d:\n%s", code, out)
	}
	for _, want := range []string{"ann-1: 1 games", "ann-2: 1 games", "clients=2 done=2"} {
		if !strings.Contains(out, want) {
			t.Errorf("output has no %q:\n%s", want, out)
		}
	}
}

// TestRunBadArgs checks invalid command lines exit with code 2.
//
// Example:
//
//	-n 0 → 2, "-n must be at least 1"
func TestRunBadArgs(t *testing.T) {
	for _, args := range [][]string{
		{"-n", "0"},
		{"-games", "-1"},
		{"-delay", "-1s"},
		{"-bogus"},
		{"extra"},
	} {
		if code, _, errOut := runCmd(t, context.Background(), args...); code != exitBadArgs {
			t.Errorf("%v: exit code %d, want %d (stderr: %s)", args, code, exitBadArgs, errOut)
		}
	}
}

// TestRunHelp checks -h prints usage and is not an error.
//
// Example:
//
//	-h → exit 0, usage on stderr
func TestRunHelp(t *testing.T) {
	code, _, errOut := runCmd(t, context.Background(), "-h")
	if code != exitOK || !strings.Contains(errOut, "-games") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
}

// TestRunNoServer checks an unreachable server makes the bots fail and
// the exit code 1.
//
// Example:
//
//	-addr with nothing listening → "failed=1", exit 1
func TestRunNoServer(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()

	code, out, _ := runCmd(t, context.Background(), "-addr", addr)
	if code != exitFailed || !strings.Contains(out, "failed=1") {
		t.Fatalf("exit %d, output:\n%s", code, out)
	}
}

// TestRunCtrlC checks Ctrl-C (a cancelled context) stops a waiting bot
// cleanly, with exit code 0.
//
// Example:
//
//	one lonely bot, Ctrl-C → "cancelled=1", exit 0
func TestRunCtrlC(t *testing.T) {
	addr := startServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)

	code, out, _ := runCmd(t, ctx, "-addr", addr, "-n", "1")
	if code != exitOK || !strings.Contains(out, "cancelled=1") {
		t.Fatalf("exit %d, output:\n%s", code, out)
	}
}
