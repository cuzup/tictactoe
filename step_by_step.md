# Step-by-Step Implementation Plan

This plan builds the system in [architecture.md](architecture.md) in **small, separate steps**, split into two parts:

- **Part 1: Backend** builds the `server` binary completely: rules, protocol, connections, matchmaking, games, operations and load testing. It's tested with Go integration tests and `nc`, so it needs no client.
- **Part 2: Frontend** builds the `client` binary on top of the finished server: event loop, bots, terminal UI, the multi-instance demo and the README.

Each step:

- adds one small piece (usually one file, or part of one file),
- teaches a few specific Go concepts,
- ends with something you can **run or test**,
- ends with a **git commit**.

Rule of thumb: don't start step N+1 until step N's "Done when" check passes. If a step feels too big, split it.

Each step uses this format:

> **Goal**: what you build · **Files**: what you touch · **Learn**: Go concepts · **Do**: tasks · **Done when**: how to check · **Gotchas**: common mistakes · **Commit**: suggested message · **Arch**: section of architecture.md

---

## Progress checklist

```
PART 1: BACKEND (server)
  Phase 0  Setup                        [ ] 0.1
  Phase 1  game (pure rules)            [ ] 1.1  [ ] 1.2  [ ] 1.3  [ ] 1.4
  Phase 2  protocol (wire format)       [ ] 2.1  [ ] 2.2
  Phase 3  First network contact        [ ] 3.1
  Phase 4  Player (connection)          [ ] 4.1  [ ] 4.2  [ ] 4.3
  Phase 5  Matchmaker                   [ ] 5.1  [ ] 5.2  [ ] 5.3
  Phase 6  Session (the game)           [ ] 6.1  [ ] 6.2  [ ] 6.3  [ ] 6.4  [ ] 6.5
  Phase 7  Server operations            [ ] 7.1  [ ] 7.2  [ ] 7.3
  Phase 8  Backend hardening            [ ] 8.1  [ ] 8.2
           ── backend milestone: a complete, tested server you can play with nc ──

PART 2: FRONTEND (client)
  Phase 9  Client foundations           [ ] 9.1  [ ] 9.2
  Phase 10 Drivers (bot + TUI)          [ ] 10.1 [ ] 10.2 [ ] 10.3 [ ] 10.4
  Phase 11 Multi-instance demo & docs   [ ] 11.1 [ ] 11.2
           ── final milestone: 1 / 2 / 10 / 100 clients, ready to present ──
```

Order of work:

```
 PART 1: BACKEND
 0 Setup ─► 1 game ─► 2 protocol ─► 3 echo server ─► 4 Player ─► 5 Matchmaker ─► 6 Session
                                                                                     │
                                         8 Hardening ◄── 7 Server ops ◄──────────────┘
                                             │
 ════════════════════════════════════════════╪═══════════════════════════ server done
 PART 2: FRONTEND                            ▼
                    9 Client foundations ─► 10 Drivers ─► 11 Demo & docs
```

The frontend only uses `internal/game` and `internal/protocol` from Part 1. It never imports `internal/server`. It talks to the server only over the network.

---

# PART 1: BACKEND

---

## Phase 0: Setup

### Step 0.1: Toolchain, module and layout

- **Goal**: an empty project that builds and tests.
- **Files**: `go.mod`, `Makefile`, `.gitignore`, empty `cmd/server/main.go`, `cmd/client/main.go`, directories `internal/{game,protocol,server,client}`.
- **Learn**: Go modules, `go.mod` / `go.sum`, why `internal/` packages can't be imported from outside the module, `package main` versus library packages.
- **Do**:
  1. Upgrade Go to 1.22+ (this machine has 1.18.1). Check with `go version`.
  2. `git init`, then `go mod init github.com/<you>/tiktactoe`.
  3. Create the directories and two `main.go` files that print `"server"` / `"client"`.
  4. Makefile targets: `build`, `test` (`go test -race ./...`), `vet`, `run-server`.
  5. `.gitignore`: `bin/`, binaries.
- **Done when**: `make build && make test` succeed (the test step reports "no test files").
- **Gotchas**: module path vs folder name. Imports use the module path: `github.com/<you>/tiktactoe/internal/game`.
- **Commit**: `chore: project skeleton`
- **Arch**: §2

---

## Phase 1: `internal/game` (pure rules, no I/O)

This phase is pure logic, so it's a good place to practise Go basics and table-driven tests before any concurrency. The client reuses this package later.

### Step 1.1: `Mark` type

- **Goal**: represent `Empty`, `X`, `O`.
- **Files**: `internal/game/mark.go`, `mark_test.go`
- **Learn**: named types, `const` + `iota`, methods on value types, the `fmt.Stringer` interface.
- **Do**:
  - `type Mark uint8` with `Empty`, `X`, `O` via `iota`.
  - `func (m Mark) Other() Mark` (X↔O, Empty→Empty).
  - `func (m Mark) String() string` → `"X"`, `"O"`, `"."`.
  - `func ParseMark(s string) (Mark, error)`.
- **Done when**: `go test ./internal/game` passes, covering `Other`, `String` and the round trip through `ParseMark`.
- **Gotchas**: `Empty` must be `0` so a zero-valued `Board` is empty.
- **Commit**: `feat(game): Mark type`

### Step 1.2: `Board` and win detection

- **Goal**: a 3×3 board that knows who has won.
- **Files**: `internal/game/board.go`, `board_test.go`
- **Learn**: arrays vs slices (`[9]Mark` is a value and is copied), package-level `var` tables, **table-driven tests** with `t.Run`.
- **Do**:
  - `type Board [9]Mark`
  - `var lines = [8][3]int{...}` (rows, cols, diagonals)
  - `Winner() Mark`, `Full() bool`, `Free() []int`
- **Done when**: table tests cover all 8 lines for both X and O, an empty board, a full board with no winner, and a full board with a winner.
- **Gotchas**: `Winner` must ignore lines of three `Empty` cells.
- **Commit**: `feat(game): board and win detection`
- **Arch**: §9

### Step 1.3: Board ↔ string

- **Goal**: the wire form `"X.O.X...."`.
- **Files**: `board.go`, `board_test.go`
- **Learn**: `strings.Builder`, byte vs rune, returning `error` values, `fmt.Errorf` with `%w`.
- **Do**: `func (b Board) String() string`, `func ParseBoard(s string) (Board, error)` (length must be 9, only `X`, `O`, `.`).
- **Done when**: round-trip test `ParseBoard(b.String()) == b`. Bad inputs return errors.
- **Commit**: `feat(game): board string encoding`

### Step 1.4: `Game` with `Move()`

- **Goal**: the full rules: turn order, validation, outcome.
- **Files**: `internal/game/game.go`, `game_test.go`
- **Learn**: structs, **pointer receivers** (`*Game` because `Move` changes state) vs value receivers, **sentinel errors** (`var ErrOccupied = errors.New(...)`), `errors.Is`.
- **Do**:
  - `Status` (`InProgress`, `XWon`, `OWon`, `Draw`)
  - `Game{Board, Turn, Status, Moves}`, `New()` (X starts)
  - `Move(by Mark, cell int) error` in the order from architecture §9: game over → wrong turn → out of range → occupied → apply → win → draw → switch turn.
- **Done when**: tests cover every error, a full X win, a full O win, a draw, and **a win on the 9th move reported as a win, not a draw**.
- **Gotchas**: check the winner *before* `Full()`.
- **Commit**: `feat(game): game state machine`
- **Arch**: §9

---

## Phase 2: `internal/protocol` (wire format)

The client reuses this package later as well, so client and server can't disagree on the protocol.

### Step 2.1: Message types

- **Goal**: one shared `Msg` struct and constants for message types and error codes.
- **Files**: `internal/protocol/messages.go`, `messages_test.go`
- **Learn**: struct tags, `encoding/json`, `omitempty`, **why `Cell *int`** (0 is a valid cell but `omitempty` would drop it), typed string constants.
- **Do**:
  - `Msg` struct exactly as in architecture §10.2.
  - Constants: `TypeHello`, `TypeMove`, … and `CodeNotYourTurn`, …
  - Helper `func IntPtr(i int) *int`, plus small constructors like `NewError(code, text) Msg`.
- **Done when**: a test marshals `Msg{Type:"move", Cell:IntPtr(0)}` and the output contains `"cell":0`.
- **Commit**: `feat(protocol): message types`
- **Arch**: §10.2, §10.3

### Step 2.2: Line codec

- **Goal**: read and write one JSON message per line, with a size limit.
- **Files**: `internal/protocol/codec.go`, `codec_test.go`
- **Learn**: `io.Reader` / `io.Writer` interfaces, `bufio.Scanner` + `Buffer()` for a max line size, `bufio.Writer` + `Flush`, `bytes.Buffer` and `strings.NewReader` in tests.
- **Do**:
  - `Decoder{sc *bufio.Scanner}`: `Decode() (Msg, error)`. Map `bufio.ErrTooLong` → `ErrLineTooLong`, bad JSON → `ErrBadJSON`, end of input → `io.EOF`.
  - `Encoder`: `Encode(m Msg) error` = marshal + `'\n'` + flush.
- **Done when**: tests for a round trip of several messages, a 5 KiB line → `ErrLineTooLong`, garbage → `ErrBadJSON`, an empty reader → `io.EOF`.
- **Gotchas**: forgetting `Flush` sends nothing. Empty lines: skip them or error, but decide which.
- **Commit**: `feat(protocol): newline-delimited JSON codec`
- **Arch**: §10.1, §10.4

---

## Phase 3: First network contact (practice step)

### Step 3.1: Echo server

- **Goal**: a server that accepts many connections and echoes each `Msg` back. This step teaches the `net` package with nothing else in the way. The code turns into the real server in Phase 4.
- **Files**: `internal/server/server.go` (first version), `cmd/server/main.go`
- **Learn**: `net.Listen`, `Accept` loop, **one goroutine per connection**, `defer conn.Close()`, `go run`.
- **Do**: listen on `:7777`. For each conn, `go` a loop: `Decode` → `Encode` the same message. Log connects and disconnects with `log.Printf`.
- **Done when**: `go run ./cmd/server`, then in two terminals `nc localhost 7777` and type `{"type":"hello","name":"a"}`. Each terminal gets its own echo.
- **Gotchas**: if you forget `go` before the handler, a second `nc` blocks. Try it on purpose to see what happens.
- **Commit**: `feat(server): echo server (temporary)`

> From here until the end of Part 1, **`nc` is your client** for manual checks, and Go integration tests are your automated client.

---

## Phase 4: `Player` (the connection wrapper)

This is where the main concurrency work starts. Read architecture §5 before starting.

### Step 4.1: Player with read and write loops

- **Goal**: turn a `net.Conn` into `in` / `out` channels plus a `done` signal.
- **Files**: `internal/server/player.go`, `player_test.go`
- **Learn**: **channels** (buffered vs unbuffered), `select`, closing a channel as a broadcast signal, `sync.Once`, **`net.Pipe()`** for in-memory connection tests.
- **Do**:
  - The struct from §5: `in` (cap 8), `out` (cap 16), `done`, `closeOnce`.
  - `start()` launches `readLoop` and `writeLoop`.
  - `Close(err)`: `closeOnce.Do` → close `done`, close conn.
  - For now, `Send(m)` is a simple `select { case out <- m: case <-done: }`.
- **Done when**: with `net.Pipe()`, a test writes a line on the client end and reads it from `p.In()`. `p.Send` arrives on the client end. Closing the client end closes `p.Done()`. Calling `Close` twice doesn't panic.
- **Gotchas**: never `close(in)`, because readLoop might be sending on it. Run tests with `-race` from now on.
- **Commit**: `feat(server): Player connection wrapper`
- **Arch**: §5

### Step 4.2: Backpressure and deadlines

- **Goal**: a bad client can never block the server.
- **Files**: `player.go`, `player_test.go`
- **Learn**: the `select` + `default` non-blocking pattern, `conn.SetReadDeadline` / `SetWriteDeadline`, `errors.Is(err, os.ErrDeadlineExceeded)`.
- **Do**:
  - `Send`: add `default: Close(errSlow); return false`.
  - readLoop: `in` full → `Close(errFlood)`.
  - Set a read deadline (idle timeout) and a write deadline per message. Pass them in through a small `Config` struct.
  - Optional: writeLoop drains `out` after `done` so final messages get through.
- **Done when**: tests show that (a) a client that never reads gets closed after more than 16 sends, (b) a client that sends 100 messages with no consumer gets closed, (c) an idle client is closed after a 50 ms idle timeout.
- **Commit**: `feat(server): player backpressure and deadlines`

### Step 4.3: Handshake and the test client helper

- **Goal**: replace the echo server. Each connection must start with `hello` and gets `welcome`. Also add a small test client you'll reuse in every later backend test.
- **Files**: `server.go`, `server_test.go`, `internal/server/testclient_test.go`
- **Learn**: `time.After` / `time.NewTimer` inside `select`, `atomic.Uint64` for IDs, starting a real server in a test on `127.0.0.1:0` and reading its address, `t.Helper()` and `t.Cleanup`.
- **Do**:
  - `handle(conn)` builds the Player, waits for the first message (with a timeout), checks `type == hello` and the version, and replies `welcome{player_id}` or `error` + close. After that, keep the player open (the matchmaker comes next).
  - `testClient` helper (test-only): `dial(t, addr)`, `send(Msg)`, `expect(t, type) Msg` (with a 1 s timeout), `expectClosed(t)`.
- **Done when**: integration tests for a good `hello` → `welcome`, a bad first message → `error{handshake_required}` and close, silence → closed after the handshake timeout.
- **Gotchas**: this test client lives in a `_test.go` file. It isn't the real client, which is built in Part 2.
- **Commit**: `feat(server): handshake + test client helper`
- **Arch**: §4

---

## Phase 5: Matchmaker

### Step 5.1: Pairing with one goroutine

- **Goal**: pair players two at a time, first in first out.
- **Files**: `internal/server/matchmaker.go`, `matchmaker_test.go`
- **Learn**: **the single-owner goroutine pattern** (state owned by one goroutine, accessed only through channels), `context.Context` for stopping, **dependency injection with a function field** (`start func(a, b *Player)`) for testing.
- **Do**: `join chan *Player`, a plain `[]*Player` queue, `Run(ctx)`. When two players are available, call `start(a, b)`. Otherwise send `waiting`.
- **Done when**: a unit test with a fake `start` that records pairs: joining 5 players gives pairs (1,2), (3,4), and player 5 waiting.
- **Commit**: `feat(server): basic matchmaker`
- **Arch**: §6

### Step 5.2: Removing players who disconnect

- **Goal**: never pair with a disconnected player.
- **Files**: `matchmaker.go`, `player.go`, tests
- **Learn**: `container/list` + map for O(1) removal, callback hooks (`onClose`), a non-blocking `done` check, avoiding deadlocks (the hook selects on `ctx.Done()` too).
- **Do**: the `leave` channel, `onClose` set while queued and cleared on pairing, the liveness check when popping (§6).
- **Done when**: tests: P1 joins and disconnects, then P2 and P3 join → they pair with each other. P1 disconnects *during* the `join` of P2 → no pairing with P1.
- **Commit**: `feat(server): matchmaker removes disconnected players`

### Step 5.3: Connect the matchmaker to the server

- **Goal**: real connections get paired. The session is still a stub.
- **Files**: `server.go`, `session.go` (stub)
- **Learn**: assembling the parts in a constructor, `sync.WaitGroup` for background goroutines.
- **Do**: after the handshake → `mm.Join(p)`. The stub `runSession` just sends `match_start` to both with random X/O (`math/rand/v2`).
- **Done when**: two `nc` sessions both receive `match_start`, one as X and one as O. A third `nc` receives `waiting`. Also covered by a `testClient` integration test.
- **Commit**: `feat(server): connect matchmaker, stub session`

---

## Phase 6: Session (the game)

Read architecture §7 and §8 first. Each step adds one branch of the session's `select`.

### Step 6.1: Normal game (valid moves only)

- **Goal**: two players can finish a full game.
- **Files**: `session.go`, `session_test.go`
- **Learn**: the main `for { select {...} }` loop pattern, mapping `game.Mark` to array indexes, broadcasting to both players.
- **Do**: send `match_start` and the first `state`. In the loop, handle `move` from the current player → `g.Move` → broadcast `state` or `game_over{win/lose/draw, line/draw}`. Then close both players (post-game comes in 6.5).
- **Done when**: an integration test plays a scripted X-wins game and a scripted draw with two `testClient`s. You can also play by hand with two `nc` terminals.
- **Commit**: `feat(server): session plays a full game`

### Step 6.2: Invalid moves

- **Goal**: bad moves return an error, and the game continues.
- **Files**: `session.go`, tests
- **Learn**: `errors.Is` to map `game` errors → protocol codes (a `switch`), and why the session reads `oth.In()` as well.
- **Do**: occupied / out-of-range / missing cell → `error{...}` to the sender, same turn. A move from the other player → `not_your_turn`. Unknown message type → `bad_message`.
- **Done when**: tests for each error. The game still finishes normally afterwards.
- **Commit**: `feat(server): session rejects invalid moves`

### Step 6.3: Disconnects and `quit`

- **Goal**: whoever leaves loses.
- **Files**: `session.go`, tests
- **Learn**: `select` on several `done` channels, making sure there's no leaked goroutine when both players leave at once.
- **Do**: `<-x.Done()` / `<-o.Done()` / a `quit` message → `game_over{win, opponent_left}` to the player who's still connected.
- **Done when**: a test kills one client mid-game and the other receives `opponent_left`. A test where both close at once ends the session (check with the WaitGroup).
- **Commit**: `feat(server): forfeit on disconnect`

### Step 6.4: Turn timeout

- **Goal**: a player who stops responding loses.
- **Files**: `session.go`, tests
- **Learn**: `time.Timer` vs `time.After` (no allocation per loop iteration), the correct `Stop`/`Reset` pattern, injecting short timeouts through `Config` for fast tests.
- **Do**: start the timer at each turn and reset it only after a **valid** move. When it fires → `game_over{timeout}`.
- **Done when**: a test with a 100 ms turn timeout: the player who doesn't move loses by `timeout`. A player sending invalid moves still times out.
- **Commit**: `feat(server): turn timeout`

### Step 6.5: After the game (requeue)

- **Goal**: players can play again without reconnecting.
- **Files**: `session.go`, tests
- **Learn**: **passing ownership** between goroutines (§8). A new goroutine per player takes over reading `in`.
- **Do**: after `game_over`, start `awaitRequeue(p)` for each connected player: `requeue` → `mm.Join(p)`, `quit` / done / post-game timeout → `Close`.
- **Done when**: a test where two clients finish, both send `requeue`, and get a second `match_start`. A client that does nothing is closed after the post-game timeout.
- **Commit**: `feat(server): post-game requeue`

---

## Phase 7: Server operations

### Step 7.1: Config, flags and structured logging

- **Goal**: everything configurable, with useful logs.
- **Files**: `internal/server/config.go`, `cmd/server/main.go`
- **Learn**: `log/slog` (key-value logging, levels), `flag.Duration`, default values.
- **Do**: a `Config` struct with every server flag from architecture §15, passed into the Server. Replace `log.Printf` with `slog`. Log one line per game at the end (§7.2).
- **Done when**: `server -turn-timeout 5s -log-level debug` behaves as configured.
- **Commit**: `feat(server): config flags and slog`

### Step 7.2: Graceful shutdown

- **Goal**: Ctrl-C tells everyone and exits cleanly.
- **Files**: `server.go`, `matchmaker.go`, `session.go`, tests
- **Learn**: `signal.NotifyContext`, passing `context` cancellation through every goroutine, closing the listener to unblock `Accept`, `WaitGroup` with a timeout (wait in a goroutine + `select`).
- **Do**: the flow in architecture §14.
- **Done when**: a test cancels ctx during games, and every `testClient` receives `game_over{shutdown}` and `Run` returns. Manually: Ctrl-C the server while two `nc` sessions are mid-game.
- **Commit**: `feat(server): graceful shutdown`
- **Arch**: §14

### Step 7.3: Connection limit, accept backoff, stats

- **Goal**: protection against overload, and some visibility.
- **Files**: `server.go`
- **Learn**: `atomic.Int64` counters, `time.Ticker`, temporary `Accept` errors.
- **Do**: `MaxConns` → `server_full`. Exponential backoff on accept errors. A ticker logs `connected / waiting / games_active / games_total`.
- **Done when**: `-max-conns 2` rejects the third connection. The stats line appears every N seconds.
- **Commit**: `feat(server): conn limit, backoff, stats`

---

## Phase 8: Backend hardening

### Step 8.1: 100 simulated clients (in-process)

- **Goal**: show the server handles 100 clients at once, before any real client exists.
- **Files**: `internal/server/load_test.go`, `testclient_test.go`
- **Learn**: running N goroutine clients in one test, `go.uber.org/goleak`, `go test -race -count=3` to catch flaky timing.
- **Do**: extend `testClient` with `playRandom()` (on my turn, send a random free cell). Start 100 of them in goroutines. Check: 50 games, 100 `game_over` messages, wins == losses, draws are even, no goroutine leaks.
- **Done when**: the load test passes with `-race` several times in a row, in a few seconds.
- **Commit**: `test(server): 100-client in-process load test`

### Step 8.2: Cover the failure matrix

- **Goal**: every row of architecture §13 that applies to the server has a test, or a note saying why it doesn't.
- **Files**: tests across `internal/server`
- **Do**: walk through §13 rows 1–16, write the missing tests, and tick them off. (Row 17, the server dying, is client behaviour and is covered in Part 2.)
- **Done when**: `go test -race -cover ./internal/...` passes with good coverage (aim for ≥80% on `game`, `protocol`, `server`).
- **Commit**: `test(server): cover failure matrix`

> ### ✅ Backend milestone
> The server is complete, configurable, shuts down cleanly and has been tested with 100 simultaneous connections. Anyone can play it with two `nc` terminals. Everything from here is a client of this server.

---

# PART 2: FRONTEND

The client is a separate binary. It imports only `internal/game` (board helpers) and `internal/protocol` (wire format). It never imports `internal/server`.

---

## Phase 9: Client foundations

### Step 9.1: Minimal client

- **Goal**: a client that connects, sends `hello`, and prints every message it receives. It's like `nc`, but speaks the protocol.
- **Files**: `cmd/client/main.go`
- **Learn**: `net.Dial`, the `flag` package, reading from the network in a goroutine while `main` waits.
- **Do**: flags `-addr`, `-name`. Dial, encode `hello`, then loop `Decode` and print until EOF.
- **Done when**: against the finished server, two of these print `welcome` and `match_start`. Kill the server and both exit with a message.
- **Commit**: `feat(client): minimal dial and print`

### Step 9.2: Client core and `Driver` interface

- **Goal**: an event loop that tracks game state and hands decisions to a driver.
- **Files**: `internal/client/client.go`, `cmd/client/main.go`
- **Learn**: **interfaces** for swappable behaviour, a goroutine that turns blocking reads into a channel, one goroutine as the only writer to the connection.
- **Do**: `State{Me, Board, Turn, GameID, Opponent}`, `type Driver interface{ OnEvent(Msg, State) }`, a `moveCh` the driver writes to, and the loop from architecture §11.1. A `logDriver` that prints events, to check it works.
- **Done when**: the client with `logDriver` prints `welcome`, `waiting`, `match_start` and `state` events in order. A server error ends the loop cleanly.
- **Commit**: `feat(client): event loop and driver interface`
- **Arch**: §11

---

## Phase 10: Drivers (bot + terminal UI)

### Step 10.1: Random bot

- **Goal**: clients that play by themselves.
- **Files**: `internal/client/bot.go`
- **Learn**: non-blocking sends to `moveCh`, counting games with `-games N`.
- **Do**: on `state` with my turn → pick a random free cell (`game.Board.Free()`) → send it. On `game_over` → `requeue` if games remain, otherwise `quit`. Print a one-line summary.
- **Done when**: `client -bot & client -bot` both print a result, and the results match (win/lose or draw/draw).
- **Commit**: `feat(client): random bot`

### Step 10.2: Smarter bot

- **Goal**: a bot that makes reasonable moves (win > block > center > corner > random).
- **Files**: `bot.go`, `bot_test.go`
- **Learn**: reusing `game.Board.Winner()` by trying moves on a **copy** (arrays copy by value, so this is free), keeping strategy as a pure function so it's easy to test.
- **Do**: `func chooseMove(b game.Board, me game.Mark) int`.
- **Done when**: unit tests show it takes a winning move and blocks the opponent's winning move. Two smart bots mostly draw.
- **Commit**: `feat(client): bot win/block strategy`

### Step 10.3: Terminal UI

- **Goal**: a person can play.
- **Files**: `internal/client/tui.go`
- **Learn**: reading stdin in its own goroutine (`bufio.Scanner(os.Stdin)`), why stdin must not block the network loop, `strconv.Atoi`, converting cells 1–9 ↔ 0–8.
- **Do**: render the board (architecture §11.2), prompt only on my turn, `q` → quit, show server errors, ask "play again? (y/n)" after a game.
- **Done when**: you play against a bot (`client` vs `client -bot -delay 500ms`) and against another person in a second terminal.
- **Commit**: `feat(client): terminal UI`

### Step 10.4: Client flags, signals and exit codes

- **Goal**: a complete `cmd/client`.
- **Files**: `cmd/client/main.go`
- **Learn**: `signal.NotifyContext` (Ctrl-C sends `quit` cleanly), flag validation, `os.Exit` codes.
- **Do**: all client flags from architecture §15. Exit codes 0 = normal, 1 = connection/protocol failure, 2 = bad flags. "Connection lost" handling (§13 row 17).
- **Done when**: Ctrl-C mid-game → the opponent gets `opponent_left`, and the client exits 0. A wrong address → exit 1. Killing the server → the client prints "connection lost" and exits 1.
- **Commit**: `feat(client): flags, signals, exit codes`

---

## Phase 11: Multi-instance demo and docs

### Step 11.1: 1 / 2 / 10 / 100 real client processes

- **Goal**: show the task's requirement with real binaries.
- **Files**: `scripts/load.sh`, Makefile targets `demo-1`, `demo-2`, `demo-100`, `internal/client/e2e_test.go`
- **Learn**: shell job control (`&`, `wait`, collecting exit codes), an end-to-end Go test that starts the real server package plus N real client goroutines.
- **Do**:
  - `load.sh N`: build, start N `client -bot -quiet -name botI`, wait, print `started=N ok=… failed=… elapsed=…`.
  - An end-to-end test: in-process server + 10 bot clients from `internal/client` → all exit normally.
- **Done when**: `make demo-100` prints `ok=100 failed=0` while the server's stats log shows 50 games. `make demo-1` shows a single client waiting.
- **Commit**: `test: multi-instance demo and e2e test`

### Step 11.2: README and finishing touches

- **Goal**: a repo that's ready to present.
- **Files**: `README.md`, `Makefile`, optional `Dockerfile` and `.github/workflows/ci.yml`
- **Do**: README: quick start (3 commands), demo (1 / 2 / 100 clients), protocol summary, a link to architecture.md, design decisions and trade-offs, future work (architecture §17). Run `go vet` and `staticcheck`.
- **Done when**: a fresh `git clone` + the README commands work from start to finish.
- **Commit**: `docs: README`

> ### ✅ Final milestone
> Server and client complete. 1, 2, 10 and 100 clients all work, tests pass with `-race`, and the project is documented and ready to present.

---

## How to work through each step

```
  read the Arch section ─► write the test first (or the "Done when" check) ─► implement
          ▲                                                                       │
          │                                                                       ▼
     next step ◄──── commit ◄──── go vet + go test -race ./... green ◄──── run it by hand
```

- Keep each step to about **15–30 minutes**. If it's taking longer, split it.
- After each step, write down the Go concept you learned (a sentence is enough). These notes help when you present the work.
- If you change the design while implementing, update architecture.md in the same commit.
