// Command server runs the tic-tac-toe game server: it accepts TCP
// connections, pairs players and referees their games.
package main

import (
	"log"

	"github.com/cuzup/tiktactoe/internal/server"
)

// main starts the server on port 7777. For now it's the echo server, which
// sends every message back to its sender.
//
// Example:
//
//	$ go run ./cmd/server
//	echo server listening on [::]:7777
func main() {
	log.Fatal(server.ListenAndEcho(":7777"))
}
