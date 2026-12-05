// Command server runs the tic-tac-toe game server: it accepts TCP
// connections, pairs players and referees their games.
package main

import "fmt"

// main is the program's entry point. For now it only prints "server";
// later it will parse flags and start listening for players.
//
// Example:
//
//	$ go run ./cmd/server
//	server
func main() {
	fmt.Println("server")
}
