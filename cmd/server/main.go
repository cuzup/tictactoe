// Command server runs the tic-tac-toe game server: it accepts TCP
// connections, pairs players and referees their games.
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/cuzup/tiktactoe/internal/server"
)

// main reads the flags, sets up logging and runs the server until Ctrl-C
// (SIGINT) or SIGTERM, then shuts down gracefully. Exit code 0 means a
// clean stop; 1 means it failed to start or had to force-close clients.
//
// Example:
//
//	$ go run ./cmd/server -turn-timeout 5s -log-level debug
//	time=... level=INFO msg=listening addr=[::]:7777
//	^C
//	time=... level=INFO msg="shutting down"
//	time=... level=INFO msg=stopped
func main() {
	cfg := server.DefaultConfig()
	cfg.RegisterFlags(flag.CommandLine)
	var level slog.Level // slog.Level can parse "debug", "info", "warn", "error"
	flag.TextVar(&level, "log-level", slog.LevelInfo, "log level: debug, info, warn or error")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

	// ctx is cancelled on the first Ctrl-C / SIGTERM; that starts shutdown.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := server.New(cfg, log)
	if err := srv.ListenAndServe(ctx); err != nil {
		log.Error("server failed", "err", err)
		stop()
		os.Exit(1)
	}
}
