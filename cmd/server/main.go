// Command server runs the tic-tac-toe game server: it accepts TCP
// connections, pairs players and referees their games.
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"

	"github.com/cuzup/tiktactoe/internal/server"
)

// main reads the flags, sets up logging and runs the server.
//
// Example:
//
//	$ go run ./cmd/server -turn-timeout 5s -log-level debug
//	time=... level=INFO msg=listening addr=[::]:7777
func main() {
	cfg := server.DefaultConfig()
	cfg.RegisterFlags(flag.CommandLine)
	var level slog.Level // slog.Level can parse "debug", "info", "warn", "error"
	flag.TextVar(&level, "log-level", slog.LevelInfo, "log level: debug, info, warn or error")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	srv := server.New(cfg, log)
	if err := srv.ListenAndServe(context.Background()); err != nil {
		log.Error("server failed", "err", err)
		os.Exit(1)
	}
}
