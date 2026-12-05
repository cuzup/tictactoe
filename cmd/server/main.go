// Command server runs the tic-tac-toe game server: it accepts TCP
// connections, pairs players and referees their games.
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/cuzup/tiktactoe/internal/server"
)

// main starts the server on port 7777 with the default settings.
//
// Example:
//
//	$ go run ./cmd/server
//	time=... level=INFO msg=listening addr=[::]:7777
func main() {
	srv := server.New(server.DefaultConfig(), slog.Default())
	if err := srv.ListenAndServe(context.Background(), ":7777"); err != nil {
		slog.Error("server failed", "err", err)
		os.Exit(1)
	}
}
