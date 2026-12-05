// Command client runs one or more bot players against the tic-tac-toe
// server over TCP. It's how the server is load-tested with 1, 2, 10 or 100
// clients at once, and it gives you a bot opponent to play in the web app.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/cuzup/tiktactoe/internal/client"
)

// Exit codes.
const (
	exitOK      = 0 // every bot finished (or was stopped with Ctrl-C)
	exitFailed  = 1 // at least one bot failed: no server, connection lost, ...
	exitBadArgs = 2 // the command line was wrong
)

// main runs the bots until they finish or Ctrl-C is pressed, then exits
// with the code from run.
//
// Example:
//
//	$ go run ./cmd/client -n 10 -games 3
//	bot-4: 3 games, 0 win, 0 loss, 3 draw
//	...
//	clients=10 done=10 cancelled=0 failed=0 results=30 win=0 lose=0 draw=30 elapsed=12ms
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run is the whole program apart from process setup, so tests can call
// it directly: it parses args, starts the bots, prints their results and
// returns the exit code.
//
// Example:
//
//	run(ctx, []string{"-n", "2", "-games", "1"}, os.Stdout, os.Stderr) // 0
//	run(ctx, []string{"-n", "0"}, os.Stdout, os.Stderr)                // 2
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("client", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", "localhost:7777", "server TCP address")
	name := fs.String("name", "bot", `player name; with -n > 1 bots are named "<name>-1", "<name>-2", ...`)
	n := fs.Int("n", 1, "how many bot clients to run at once")
	games := fs.Int("games", 1, "games each bot plays before quitting (0 = until Ctrl-C)")
	delay := fs.Duration("delay", 0, "pause before each move, e.g. 500ms, to make games watchable")
	random := fs.Bool("random", false, "play random legal moves instead of the win/block strategy")
	quiet := fs.Bool("quiet", false, "print only the final summary line")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitBadArgs
	}
	switch {
	case fs.NArg() > 0:
		fmt.Fprintf(stderr, "unexpected argument %q\n", fs.Arg(0))
		return exitBadArgs
	case *n < 1:
		fmt.Fprintln(stderr, "-n must be at least 1")
		return exitBadArgs
	case *games < 0:
		fmt.Fprintln(stderr, "-games must be 0 or more")
		return exitBadArgs
	case *delay < 0:
		fmt.Fprintln(stderr, "-delay must not be negative")
		return exitBadArgs
	}
	if *n%2 == 1 && !*quiet {
		fmt.Fprintln(stderr, "note: with an odd -n one bot may wait for an opponent (another client, or you in the web app) until you press Ctrl-C")
	}

	start := time.Now()
	var (
		mu     sync.Mutex // guards the counters and stdout
		totals client.Summary
		done   int
		cancel int
		failed int
		wg     sync.WaitGroup
	)
	for i := range *n {
		botName := *name
		if *n > 1 {
			botName = fmt.Sprintf("%s-%d", *name, i+1)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			sum, err := client.Play(ctx, client.Options{
				Addr: *addr, Name: botName, Games: *games, Delay: *delay, Random: *random,
			})

			mu.Lock()
			defer mu.Unlock()
			totals.Games += sum.Games
			totals.Wins += sum.Wins
			totals.Losses += sum.Losses
			totals.Draws += sum.Draws
			switch {
			case err == nil:
				done++
			case errors.Is(err, context.Canceled):
				cancel++
			default:
				failed++
			}
			if *quiet {
				return
			}
			if err != nil && !errors.Is(err, context.Canceled) {
				fmt.Fprintf(stdout, "%s (failed: %v)\n", sum, err)
			} else {
				fmt.Fprintln(stdout, sum)
			}
		}()
	}
	wg.Wait()

	fmt.Fprintf(stdout, "clients=%d done=%d cancelled=%d failed=%d results=%d win=%d lose=%d draw=%d elapsed=%s\n",
		*n, done, cancel, failed, totals.Games, totals.Wins, totals.Losses, totals.Draws,
		time.Since(start).Round(time.Millisecond))
	if failed > 0 {
		return exitFailed
	}
	return exitOK
}
