# Tic-tac-toe over the network

A multiplayer tic-tac-toe **server in Go** that pairs whoever connects and referees their games. There are two kinds of client:

- a **web app** (Next.js) for people
- a **Go bot client** that runs 1, 2, 10 or 100 players with one command

```
 browser (web app) ──WebSocket──► :7778/ws ─┐
                                            ├─► handshake ─► matchmaker ─► one goroutine per game
 bin/client -n 100 ─────TCP─────► :7777 ────┤
 nc localhost 7777 ─────TCP─────► :7777 ────┘
```

Everyone meets in the same queue, so a person in a browser can play a Go bot or someone typing JSON into `nc`. The server checks every rule. Clients only show the game and send moves.

## How the task's requirements are met

| Requirement | Where |
|---|---|
| Server: one instance, listens for network connections | `cmd/server`: TCP `:7777` (plus WebSocket `:7778` for browsers) |
| Server: pairs clients and runs tic-tac-toe between them | first-come-first-served matchmaker; one goroutine owns each game's board |
| Client: run in 1, 2, 10 or 100 instances | `bin/client -n 100` (or `make demo-1 / demo-2 / demo-10 / demo-100`) |
| Client: a simple interface to make moves and see the opponent's | the web app: click a square or press 1–9; opponent moves appear live |

## Quick start

You need **Go 1.24+**, plus **Node.js 20.9+ and pnpm** for the web app.

```sh
make dev            # builds and starts the server, installs and starts the web app
                    # → open http://localhost:3000 in two windows and play yourself
```

Or run the pieces separately:

```sh
make build && ./bin/server          # terminal 1: TCP :7777, WebSocket :7778
make web-install && make web-dev    # terminal 2: http://localhost:3000
./bin/client -delay 500ms           # terminal 3 (optional): a bot opponent for you
```

### 1, 2, 10 or 100 clients

With the server running:

```sh
make demo-1      # one bot waits for an opponent (join it from the browser, or Ctrl-C)
make demo-2      # two bots play a slow, readable game
make demo-100    # 100 bots × 3 games at once
# clients=100 done=100 cancelled=0 failed=0 results=300 win=132 lose=132 draw=36 elapsed=83ms
```

`bin/client -h` lists the flags: `-n`, `-games`, `-delay`, `-random`, `-quiet`, `-name`, `-addr`.

### Playing with `nc`

The protocol is one JSON object per line, so you can play by hand:

```
$ nc localhost 7777
{"type":"hello","name":"me","version":1}
{"type":"welcome","player_id":1}
{"type":"waiting"}
...
{"type":"move","cell":4}
```

## Protocol

| Client → server | Server → client |
|---|---|
| `hello {name, version:1}` | `welcome {player_id}` |
| `move {cell: 0..8}` | `waiting` |
| `requeue` (play again) | `match_start {game_id, you, opponent, turn_timeout_ms}` |
| `quit` | `state {board: "X.O......", turn, last_move?}` |
| | `game_over {result: win\|lose\|draw, reason: line\|draw\|opponent_left\|timeout\|shutdown, board}` |
| | `error {code, msg}` |

Squares are numbered 0–8 from the top-left, row by row. A bad move gets an `error` (`cell_taken`, `bad_cell`, `not_your_turn`, …), and the player keeps their turn. Full details are in [architecture.md §10](architecture.md#10-component-protocol-wire-format).

## Project layout

```
cmd/server        server binary: flags, signals, logging
cmd/client        bot client binary: runs N bots, prints a summary
internal/game     the rules: board, turns, win/draw (pure, no I/O)
internal/protocol message types + newline-delimited JSON codec
internal/server   Player (one connection), Matchmaker, Session (one game), WebSocket adapter
internal/client   one bot's connection loop + its move strategy
web/              Next.js app: lib/ (protocol, reducer, socket) + components/
```

## Design decisions

- **The server is the only referee.** Clients never decide the outcome. Invalid moves are rejected with an error code, and the same player keeps the turn.
- **No locks around game state.** Each game's board belongs to one goroutine. Moves arrive as messages and are applied one at a time. The matchmaker's queue works the same way.
- **A slow or misbehaving client can't stall anyone.** Each connection has its own read and write goroutines with small buffers. `Send` never blocks: a client that doesn't read, or that floods messages, is disconnected.
- **Every way a game can end is handled:**
  - a win
  - a draw
  - the opponent disconnecting or quitting: the other player wins
  - the 30 s turn timeout: the slow player loses
  - server shutdown: everyone is told `game_over{shutdown}` before the connection closes
- **One code path for browsers and TCP.** A WebSocket connection is wrapped in a `net.Conn` adapter, so browsers go through exactly the same handshake, matchmaker and session code.
- **Web client logic is a pure reducer**, `(state, event) → state`. It's tested without a browser, and the React hook only connects it to the WebSocket.
- **Trade-offs:**
  - Everything is in memory, in one process.
  - There's no reconnect: a dropped connection forfeits the game.
  - The server is plain `ws://` / TCP, with no TLS.

  See [architecture.md §17](architecture.md#17-limits-and-scaling-beyond-one-instance) for how this would scale and what's next.

## Tests

```sh
make test        # Go, with the race detector: unit + integration against a real server
make web-check   # web: lint, typecheck, unit tests (incl. against the real Go binary)
make web-e2e     # web: Playwright in real Chromium (starts its own servers)
```

What they cover:
- **Game outcomes:** wins, draws, a win on the 9th move.
- **Rejected moves:** every invalid-move error.
- **Leaving early:** disconnects, quitting, turn timeouts.
- **Unhappy clients:** slow clients, flooding clients, idle clients.
- **Server limits:** a full server, accept errors, shutdown.
- **WebSocket:** origin checks, and a browser player against a TCP player.
- **Load:** 100 simultaneous clients.
- **Every failure-matrix row:** each row in [architecture.md §13](architecture.md#13-failure-handling-matrix) has a test (see `internal/server/failure_matrix_test.go`).
- **No leaks:** `goleak` checks that no test leaves a goroutine running.

## Configuration

The server's flags have sensible defaults. The most useful are:

| Flag | Default | Purpose |
|---|---|---|
| `-turn-timeout` | `30s` | time to make a move |
| `-max-conns` | `10000` | connection limit |
| `-ws-origins` | `localhost:3000,…` | which websites may connect |
| `-log-level` | `info` | `debug` logs each message |

`./bin/server -h` lists them all. To point the web app at another server, set `NEXT_PUBLIC_SERVER_URL=wss://host/ws` (default `ws://localhost:7778/ws`).

## Documentation

- [architecture.md](architecture.md): components, goroutine diagrams, protocol, failure handling, shutdown, testing.
- [web/README.md](web/README.md): working on the web app on its own.
