# Tic-Tac-Toe over the Network: Architecture

This document describes the architecture of the three parts:

- **`server`** (Go): a single process. It accepts TCP connections (and WebSocket connections from browsers), pairs clients and runs games. It checks every rule.
- **web app** (Next.js, `web/`): how people play, in a browser. It only displays the game and sends moves.
- **`client`** (Go): a bot client, run as 1–100+ instances with one command. It's how the server is load-tested, and a ready-made opponent for the web app.

Contents:

1. [System context](#1-system-context)
2. [Package layout and dependencies](#2-package-layout-and-dependencies)
3. [Server goroutine and channel topology](#3-server-goroutine-and-channel-topology)
4. [Component: Server (accept loop and lifecycle)](#4-component-server-accept-loop-and-lifecycle)
5. [Component: Player (connection)](#5-component-player-connection)
6. [Component: Matchmaker](#6-component-matchmaker)
7. [Component: Session (one game)](#7-component-session-one-game)
8. [Player ownership hand-off](#8-player-ownership-hand-off)
9. [Component: game (pure rules)](#9-component-game-pure-rules)
10. [Component: protocol (wire format)](#10-component-protocol-wire-format)
11. [Component: Client](#11-component-client)
12. [Sequence diagrams](#12-sequence-diagrams)
13. [Failure handling matrix](#13-failure-handling-matrix)
14. [Graceful shutdown](#14-graceful-shutdown)
15. [Configuration](#15-configuration)
16. [Testing architecture](#16-testing-architecture)
17. [Limits and scaling beyond one instance](#17-limits-and-scaling-beyond-one-instance)

---

## 1. System context

```
      clients (1, 2, 10, 100 ... instances)                                one server process

 ┌──────────────────────────────┐
 │ browser: web app (Next.js)   │──┐  WebSocket ws://host:7778/ws
 └──────────────────────────────┘  │  (same JSON lines)                 ┌──────────────────────────┐
 ┌──────────────────────────────┐  │                                    │   server                 │
 │ browser: web app (Next.js)   │──┼───────────────────────────────────►│     :7778  WebSocket     │
 └──────────────────────────────┘  │                                    │     :7777  TCP           │
                                   │                                    │                          │
 ┌──────────────────────────────┐  │  TCP, newline-delimited JSON       │  - accepts connections   │
 │ bin/client -n 100            │──┼───────────────────────────────────►│  - handshake (hello)     │
 │ (100 bot goroutines,         │  │  one connection per client,        │  - FIFO matchmaking      │
 │  one connection each)        │  │  long-lived, both directions       │  - 1 goroutine per game  │
 └──────────────────────────────┘  │                                    │  - checks every rule     │
 ┌──────────────────────────────┐  │                                    │  - in memory, no DB      │
 │ nc localhost 7777 (by hand)  │──┘                                    └──────────────────────────┘
 └──────────────────────────────┘
```

All clients meet in the same matchmaker: a person in a browser can play a Go bot or someone using `nc`.

Key properties:

| Property | Decision |
|---|---|
| Transport | TCP with one JSON object per line (`\n` terminated). Browsers use WebSocket carrying the same lines (one per WebSocket message) |
| Rule checking | Server only. Clients never decide the outcome |
| State | In memory, in one process. Nothing survives a restart |
| Concurrency model | Goroutines plus channels. A game's board is owned by one goroutine, so it needs no lock |
| Dependencies | Go: standard library plus `gorilla/websocket` (tests also use `goleak`). Web: Next.js, React, Tailwind |

---

## 2. Package layout and dependencies

```
tiktactoe/
├── cmd/
│   ├── server/main.go          flags, signals, logger → server.New(cfg).ListenAndServe(ctx)
│   └── client/main.go          flags → N × client.Play(ctx, opts) at once, summary, exit code
├── internal/
│   ├── game/                   pure rules, no I/O
│   ├── protocol/               message types + line-JSON codec
│   ├── server/                 server.go, ws.go, player.go, matchmaker.go, session.go, config.go
│   └── client/                 client.go (bot connection loop), bot.go (move strategy)
├── web/                        Next.js app (TypeScript)
│   ├── app/                    layout.tsx, page.tsx
│   ├── components/             Game, BoardGrid, NameForm, TurnTimer, NoticeToast, ...
│   ├── lib/                    protocol.ts, board.ts, game.ts (reducer), socket.ts, useGame.ts
│   └── e2e/                    Playwright browser tests
├── Makefile
└── README.md
```

Go dependencies point downward only. `game` and `protocol` don't import each other or anything above them:

```
        cmd/server                      cmd/client
            │                               │
            ▼                               ▼
     internal/server                 internal/client
        │       │                       │       │
        │       └──────────┐  ┌─────────┘       │
        ▼                  ▼  ▼                 ▼
  internal/game      internal/protocol     internal/game
  (rules)            (wire format)         (bot strategy uses
                                            Board helpers)
```

`internal/client` imports `game` only for the bot's win/block checks. It never decides who wins. Neither client imports `internal/server`: both talk to it over the network. The web app re-declares the protocol in TypeScript (`web/lib/protocol.ts`); its tests parse the exact JSON lines the Go server sends, so the two can't drift silently.

---

## 3. Server goroutine and channel topology

This is the server at runtime with three connected players. A and B are in a game and C is waiting.

```
                               ┌──────────────────────────────────────────────────────────────┐
                               │                         SERVER PROCESS                       │
                               │                                                              │
   TCP conn A ◄───────────────►│  ┌─────────────────── Player A ───────────────────┐          │
                               │  │  readLoop  ──decode──► in  (chan Msg, cap 8)   │          │
                               │  │  writeLoop ◄─encode─── out (chan Msg, cap 16)  │          │
                               │  │  done (chan struct{}), closeOnce               │          │
                               │  └──────────────┬────────────────▲────────────────┘          │
                               │                 │ A.in           │ A.Send()                  │
                               │                 ▼                │                           │
                               │        ┌─────────────────────────┴──────────┐                │
                               │        │   Session goroutine  (game #17)    │                │
                               │        │   owns: game.Game, turn timer      │                │
                               │        │   select on A.in, B.in, A.done,    │                │
                               │        │          B.done, timer, ctx.Done   │                │
                               │        └─────────────────────────┬──────────┘                │
                               │                 ▲                │ B.Send()                  │
                               │                 │ B.in           ▼                           │
   TCP conn B ◄───────────────►│  ┌─────────────────── Player B ───────────────────┐          │
                               │  │  readLoop / writeLoop / in / out / done        │          │
                               │  └────────────────────────────────────────────────┘          │
                               │                                                              │
                               │                                                              │
   TCP conn C ◄───────────────►│  ┌─────────────────── Player C ───────────────────┐          │
                               │  │  readLoop / writeLoop / in / out / done        │          │
                               │  └──────────────┬─────────────────────────────────┘          │
                               │                 │ on close: onClose hook ──► leave           │
                               │                 ▼                                            │
                               │        ┌────────────────────────────────────┐                │
   accept loop ──handshake──►  │  join  │   Matchmaker goroutine (exactly 1) │  pair ──► go   │
   (1 goroutine) + per-conn    │ ─────► │   owns: waiting queue [C]          │  runSession()  │
   handshake goroutine         │        │   select on join, leave, ctx.Done  │                │
                               │        └────────────────────────────────────┘                │
                               │                                                              │
                               │  stats ticker (optional): logs connected / waiting / games   │
                               └──────────────────────────────────────────────────────────────┘
```

Goroutine count is about `2 + 2·connections + games + handshakes in progress`. With 100 clients in 50 games that's about 252 goroutines, which is trivial for Go.

**Concurrency rules** (each piece of state has exactly one owner):

| State | Owner (only goroutine that touches it) | Others interact via |
|---|---|---|
| `net.Conn` read side | Player.readLoop | — |
| `net.Conn` write side | Player.writeLoop | `out` channel |
| waiting queue | Matchmaker | `join`, `leave` channels |
| `game.Game` (board, turn) | Session | `in` channels of the two players |
| a Player's `in` channel (consumer side) | whichever stage currently owns the Player (see §8) | — |
| server counters | `atomic.Int64` | — |

---

## 4. Component: Server (accept loop and lifecycle)

File: `internal/server/server.go`

```go
type Server struct {
    cfg      Config
    log      *slog.Logger
    mm       *Matchmaker
    sessions sync.WaitGroup   // running sessions
    conns    sync.WaitGroup   // live players
    nextID   atomic.Uint64
    connected, gamesActive, gamesTotal atomic.Int64   // stats
    upgrader websocket.Upgrader                       // for /ws
}

func (s *Server) ListenAndServe(ctx context.Context) error            // TCP + WebSocket from cfg
func (s *Server) Serve(ctx context.Context, ln net.Listener) error     // TCP only (tests)
func (s *Server) ServeWithWS(ctx context.Context, ln, wsLn net.Listener) error
```

```
 ServeWithWS(ctx, ln, wsLn)
   │
   ├─► go mm.Run(ctx)                         // matchmaker
   ├─► go stats ticker (optional)
   ├─► go serveWS(ctx, wsLn)                  // HTTP server for GET /ws (see 4.1)
   ├─► context.AfterFunc(ctx, ln.Close)       // unblocks Accept
   │
   └─► accept loop ──────────────────────────────────────────────────────────┐
         conn, err := ln.Accept()                                            │
           ├─ err && ctx done        → break, go to shutdown                 │
           ├─ err temporary          → back off (5ms → 1s) and retry         │
           └─ ok → go s.serveConn(ctx, conn) ────────────────────────────────┘

 serveConn(ctx, conn)                    // shared by TCP and WebSocket
   ├─ connected+1 > MaxConns  → write error "server_full", close
   └─ else handle(ctx, conn)

 handle(ctx, conn)
   ├─► p := newPlayer(id, conn, cfg); p.start()     // starts read/write loops
   ├─► msg := wait for first msg on p.in (≤ HandshakeTimeout)
   │      ├─ not "hello" / bad version / timeout → p.Send(error) ; p.Close()
   │      └─ ok → p.name = msg.Name
   ├─► p.Send(welcome{player_id})
   └─► mm.Join(p)                                   // hands ownership to matchmaker

 shutdown (after the accept loop exits)
   ├─► mm stops (ctx), sends game_over/shutdown to the waiting players
   ├─► sessions see ctx.Done → send game_over{reason: shutdown}
   └─► wait sessions + conns, up to ShutdownGrace, then force-close
```

### 4.1 WebSocket transport (browsers)

File: `internal/server/ws.go`

Browsers can't open raw TCP sockets, so a small HTTP server answers `GET /ws` on `cfg.WSAddr` (`:7778`). After the upgrade, the connection is wrapped in **`wsConn`, an adapter that implements `net.Conn`**, and goes through the same `serveConn` → `handle` path as TCP. Nothing after that point knows the difference.

```
 GET /ws ──► origin check ──► conns.Add(1) ──► Upgrade ──► wsConn{ws} ──► serveConn ──► Player ...
               │                                              │
               └─ unknown website → 403                       ├─ Read:  each incoming WS message + "\n"
                                                              ├─ Write: one outgoing WS text message per call
                                                              └─ deadlines map to the WebSocket's deadlines
```

- **Why gorilla/websocket:** `Player.Close` stops reading by moving the read deadline to "now", then still writes the final `game_over`. With gorilla a passed read deadline only ends reading, so that still works. (With `coder/websocket` an expired deadline closes the whole connection.)
- **Origin check:** requests with no `Origin` (Go tests, CLIs) and same-origin requests are allowed; other sites must match `-ws-origins` (default `localhost:3000,127.0.0.1:3000`).
- **Shutdown:** the connection is counted (`conns.Add`) *before* the upgrade, while `http.Server.Shutdown` still waits for the handler. After the upgrade, the normal player shutdown path closes it.

---

## 5. Component: Player (connection)

File: `internal/server/player.go`

The Player wraps one `net.Conn` and turns the socket into two channels. Nothing else in the server touches the socket.

```go
type Player struct {
    ID        uint64
    Name      string
    conn      net.Conn
    in        chan protocol.Msg   // cap 8,  client → server
    out       chan protocol.Msg   // cap 16, server → client
    done      chan struct{}       // closed exactly once on any termination
    closeOnce sync.Once
    closeErr  error               // why it closed (for logs)
    onClose   func(*Player)       // set by matchmaker while queued
}

func (p *Player) Send(m protocol.Msg) bool  // never blocks
func (p *Player) Close(reason error)        // idempotent
func (p *Player) Done() <-chan struct{}
func (p *Player) In()   <-chan protocol.Msg
```

```
                        ┌─────────────────────────── Player ───────────────────────────┐
                        │                                                              │
   socket ─────bytes───►│ readLoop                                                     │
                        │   loop:                                                      │
                        │     conn.SetReadDeadline(now + IdleTimeout)                  │
                        │     msg, err := dec.Decode()      (line ≤ 4 KiB)             │
                        │     err (EOF / timeout / too long / bad JSON) → Close(err)   │
                        │     select {                                                 │
                        │       case in <- msg:            ok                          │
                        │       case <-done:               return                      │
                        │       default:                   Close(errFlood)  ◄── client │
                        │     }                                 spams faster than the  │
                        │                                       owner reads            │
                        │                                                              │
                        │ in  ═══════════════════════════════════════════► owner stage │
                        │                                                              │
                        │ out ◄═══════════════════════════════════════════ Send(msg)   │
                        │                                                              │
   socket ◄────bytes────│ writeLoop                                                    │
                        │   loop: select {                                             │
                        │     case msg := <-out:                                       │
                        │         conn.SetWriteDeadline(now + WriteTimeout)            │
                        │         enc.Encode(msg)  → err → Close(err)                  │
                        │     case <-done:                                             │
                        │         flush what's left in out (deadline-bounded) and return│
                        │   }                                                          │
                        │                                                              │
                        │ Send(msg):  select { case out <- msg: true                   │
                        │                      case <-done:   false                    │
                        │                      default:       Close(errSlow); false }  │
                        │                                                              │
                        │ Close(err): closeOnce.Do{ closeErr=err; close(done);         │
                        │                          conn.Close(); if onClose → call }   │
                        └──────────────────────────────────────────────────────────────┘
```

Design notes:

- **Neither direction blocks.** A client that doesn't read (full `out`) or floods messages (full `in`) is disconnected instead of stalling the session or matchmaker. This is the backpressure policy.
- **`done` is the single "this player is gone" signal.** Every stage `select`s on it. It is closed by `sync.Once`, so a simultaneous read error, write error and server shutdown can't panic with a double close.
- **`in` is never closed** (closing it would race with readLoop's send). Consumers detect the end through `done`.
- **Deadlines:** `IdleTimeout` on reads (e.g. 2 min, longer than any turn timeout) and `WriteTimeout` on writes (e.g. 5 s). A dead TCP peer is detected by these deadlines, not by the session.
- The writer drains `out` briefly after `done` so the final `game_over` / `error` reaches the client before the socket closes. To make that work, `Close` uses `conn.(*net.TCPConn).CloseRead()` first and closes fully once the writer exits.

---

## 6. Component: Matchmaker

File: `internal/server/matchmaker.go`

```go
type Matchmaker struct {
    join   chan *Player     // from handshake / post-game requeue
    leave  chan *Player     // from Player.onClose while queued
    queue  *list.List       // FIFO of *Player (container/list)
    index  map[uint64]*list.Element   // O(1) removal by player ID
    start  func(a, b *Player)         // = server.startSession
}

func (m *Matchmaker) Join(p *Player)          // send on join (select with ctx)
func (m *Matchmaker) Run(ctx context.Context) // single goroutine
```

```
                          ┌───────────────────── Matchmaker goroutine ────────────────────┐
   handshake ok ──┐       │                                                               │
                  ├─join─►│  case p := <-join:                                            │
   post-game      │       │      if p is already done → drop                              │
   "requeue"   ───┘       │      for queue not empty:                                     │
                          │          q := pop front                                       │
                          │          q.onClose = nil                                      │
                          │          if q is alive → pair(q, p); goto next                │
                          │          (else q died between leave and now → skip)           │
                          │      no live partner →                                        │
                          │          push back p; index[p.ID]=elem                        │
                          │          p.onClose = func(){ select{leave<-p; <-ctx.Done} }   │
                          │          p.Send(waiting)                                      │
                          │                                                               │
   Player.Close ─leave───►│  case p := <-leave:                                           │
   (while queued)         │      if elem, ok := index[p.ID] → queue.Remove(elem)          │
                          │                                                               │
                          │  case <-ctx.Done():                                           │
                          │      for each queued p: Send(game_over{shutdown}); Close      │
                          │      return                                                   │
                          │                                                               │
                          │  pair(a, b):                                                  │
                          │      randomly assign X / O                                    │
                          │      go runSession(ctx, x, o)   (wg tracked)                  │
                          └───────────────────────────────────────────────────────────────┘

   Queue example (FIFO), arrivals P1..P5:

   P1 joins   queue: [P1]                 → P1 gets "waiting"
   P2 joins   queue: []        pair(P1,P2) → game #1
   P3 joins   queue: [P3]                 → P3 gets "waiting"
   P3 drops   queue: []        (via leave)
   P4 joins   queue: [P4]                 → P4 gets "waiting"
   P5 joins   queue: []        pair(P4,P5) → game #2
```

Notes:

- **Exactly one goroutine** reads and writes the queue, so it needs no mutex.
- **Two layers of protection against pairing a dead player:** eager removal through `leave`, and a liveness check (`select { case <-q.Done(): default: }`) when popping. That check covers the window between a disconnect and its `leave` being handled.
- While a player is queued, **nobody reads `p.in`**. A well-behaved client sends nothing while waiting. A misbehaving one fills `in` (cap 8) and is dropped by the flood rule, so readLoop never blocks and disconnects are always detected.
- `onClose` is cleared before hand-off so a later disconnect (during the game) doesn't send a stale `leave`.

---

## 7. Component: Session (one game)

File: `internal/server/session.go`

```go
type session struct {
    ID      uint64
    players [2]*Player        // index by game.Mark: X=0, O=1
    g       game.Game
    timer   *time.Timer       // turn timeout, reset after each valid move
}

func (s *Server) runSession(ctx context.Context, x, o *Player)   // the Server gives it cfg, log and mm
```

### 7.1 State machine

```
                 ┌──────────────┐
   pair(x,o) ───►│   STARTING   │  send match_start{you:X, opp} to x
                 └──────┬───────┘  send match_start{you:O, opp} to o
                        │          broadcast state{board, turn:X}
                        ▼
                 ┌──────────────┐  valid move by current      ┌──────────────┐
          ┌─────►│ AWAIT_MOVE   │────────────────────────────►│  APPLY MOVE  │
          │      │ (turn = T)   │                             └──────┬───────┘
          │      └──┬───┬───┬───┘                                    │
          │         │   │   │                                        │
          │         │   │   └─ invalid move / wrong turn             │
          │         │   │      → error to sender, stay ─────┐        │
          │         │   │                                   │        │
          │         │   └─ timer fired → winner = !T        │        │
          │         │      reason "timeout"                 │        │
          │         │                                       │        │
          │         └─ X.done / O.done / "quit"             │        │
          │            → winner = other, "opponent_left"    │        │
          │                                                 │        │
          │  ◄──────────────────────────────────────────────┘        │
          │                                                          │
          │      no winner, board not full                           │
          └──── broadcast state, T = !T, reset timer ◄───────────────┤
                                                                     │
                                win (checked first) or draw          │
                 ┌──────────────┐ ◄──────────────────────────────────┘
                 │  GAME_OVER   │  send game_over{result, reason, board} to each live player
                 └──────┬───────┘
                        ▼
                 ┌──────────────┐  per live player, own goroutine:
                 │  POST_GAME   │    wait ≤ PostGameTimeout for:
                 └──────────────┘      "requeue" → mm.Join(p)   (ownership → matchmaker)
                                       "quit" / done / timeout → p.Close()
```

### 7.2 Main loop

```go
for {
    cur, oth := s.players[g.Turn], s.players[g.Turn.Other()]
    select {
    case m := <-cur.In():   s.handleFromCurrent(cur, m)   // move → g.Move(); quit → forfeit
    case m := <-oth.In():   s.handleFromOther(oth, m)     // move → error not_your_turn; quit → forfeit
    case <-cur.Done():      s.finish(oth, "opponent_left")
    case <-oth.Done():      s.finish(cur, "opponent_left")
    case <-s.timer.C:       s.finish(oth, "timeout")
    case <-ctx.Done():      s.finishShutdown()
    }
    if s.over { break }
}
```

Notes:

- **The board is never shared.** Moves come in as messages and are applied one at a time, so there are no locks and no races by construction.
- Reading **both** players' `in` while it's one player's turn is deliberate. A move out of turn gets an immediate `error{not_your_turn}`, and a `quit` from either side is handled right away instead of sitting in the buffer.
- **An invalid move is not a forfeit.** The player gets an `error` and keeps their turn, and the timer is *not* reset. That stops a client from stalling forever with bad moves.
- Win is checked **before** draw, so a winning move into the 9th cell is reported as a win.
- One `slog` line at session end: `game_id, x, o, result, reason, moves, duration`.

---

## 8. Player ownership hand-off

At any moment, exactly one stage consumes a Player's `in` channel and decides its fate. Ownership moves forward only by an explicit hand-off:

```
   TCP accept
       │
       ▼
 ┌───────────┐  hello ok   ┌────────────┐  paired   ┌───────────┐  game_over  ┌────────────┐
 │ HANDSHAKE │────────────►│  QUEUED    │──────────►│  IN GAME  │────────────►│ POST_GAME  │
 │ (handle)  │  mm.Join(p) │(matchmaker)│ go runSes │ (session) │             │ (session's │
 └─────┬─────┘             └─────┬──────┘           └─────┬─────┘             │  waiter)   │
       │                         │                        │                   └──┬──────┬──┘
       │ timeout / bad hello     │ disconnect             │ disconnect /        │      │
       │                         │ (leave)                │ shutdown            │      │
       ▼                         ▼                        ▼                     │      │
 ┌──────────────────────────────────────────────────────────────────────┐      │      │
 │                              CLOSED                                  │◄─────┘      │
 │     done closed, conn closed, goroutines exit, conns.Done()          │  quit /     │
 └──────────────────────────────────────────────────────────────────────┘  timeout    │
                                    ▲                                                 │
                                    │                    "requeue" → mm.Join(p)       │
                                    │            ┌────────────────────────────────────┘
                                    │            ▼
                                    │       back to QUEUED
```

This invariant is what keeps the design race-free. Two goroutines never compete for the same player's messages.

---

## 9. Component: game (pure rules)

File: `internal/game/game.go`. It has no I/O, no goroutines and no time. It's deterministic and fully unit-tested.

```go
type Mark uint8
const ( Empty Mark = iota; X; O )
func (m Mark) Other() Mark

type Board [9]Mark          // index layout:   0 │ 1 │ 2
                            //                ───┼───┼───
                            //                 3 │ 4 │ 5
                            //                ───┼───┼───
                            //                 6 │ 7 │ 8

var lines = [8][3]int{
    {0,1,2},{3,4,5},{6,7,8},   // rows
    {0,3,6},{1,4,7},{2,5,8},   // cols
    {0,4,8},{2,4,6},           // diagonals
}

func (b Board) Winner() Mark      // Empty if none
func (b Board) Full() bool
func (b Board) Free() []int
func (b Board) String() string    // "X.O.X...." wire form
func ParseBoard(s string) (Board, error)

type Status uint8                 // InProgress, XWon, OWon, Draw

type Game struct {
    Board  Board
    Turn   Mark                   // starts at X
    Status Status
    Moves  int
}

var ( ErrGameOver, ErrNotYourTurn, ErrOutOfRange, ErrOccupied error )

func New() Game
func (g *Game) Move(by Mark, cell int) error   // validates, applies, updates Turn/Status
```

```
  Move(by, cell)
     ├─ Status != InProgress  → ErrGameOver
     ├─ by != Turn            → ErrNotYourTurn
     ├─ cell ∉ [0,8]          → ErrOutOfRange
     ├─ Board[cell] != Empty  → ErrOccupied
     ├─ Board[cell] = by; Moves++
     ├─ Winner() == by        → Status = XWon/OWon
     ├─ else Full()           → Status = Draw
     └─ else                  → Turn = Turn.Other()
```

Errors map one-to-one to protocol error codes (`not_your_turn`, `bad_cell`, `cell_taken`, `game_over`).

---

## 10. Component: protocol (wire format)

Files: `internal/protocol/messages.go`, `codec.go`

### 10.1 Framing

```
  ┌────────────────────────────────────────────┐┌──┐┌───────────────────────────────┐┌──┐
  │ {"type":"move","cell":4}                   ││\n││ {"type":"state","board":...}  ││\n│ ...
  └────────────────────────────────────────────┘└──┘└───────────────────────────────┘└──┘
     one JSON object per line, UTF-8, max 4 KiB per line (bufio.Scanner buffer limit)
```

You can debug it by hand: `nc localhost 7777` and type `{"type":"hello","name":"me","version":1}`.

Over WebSocket the bytes are the same: the server sends one line per WebSocket message, and treats each incoming WebSocket message as one line (the trailing `\n` is optional for browsers).

### 10.2 Message struct

One flat struct with `omitempty`. With only about 10 message types, that's simpler than a typed envelope with `json.RawMessage`. `Type`, `Result`, `Reason` and `Code` are named string types (`MsgType`, ...) with constants, so typos don't compile.

```go
type Msg struct {
    Type     MsgType `json:"type"`
    // client → server
    Name     string `json:"name,omitempty"`
    Version  int    `json:"version,omitempty"`
    Cell     *int   `json:"cell,omitempty"`     // pointer: 0 is a valid cell
    // server → client
    PlayerID uint64 `json:"player_id,omitempty"`
    GameID   uint64 `json:"game_id,omitempty"`
    You      string `json:"you,omitempty"`      // "X" | "O"
    Opponent string `json:"opponent,omitempty"`
    TurnTimeoutMs int64 `json:"turn_timeout_ms,omitempty"` // for the client's countdown
    Board    string `json:"board,omitempty"`    // 9 chars: X, O, .
    Turn     string `json:"turn,omitempty"`
    LastMove *int   `json:"last_move,omitempty"`
    Result   string `json:"result,omitempty"`   // win | lose | draw
    Reason   string `json:"reason,omitempty"`   // line | draw | opponent_left | timeout | shutdown
    Code     string `json:"code,omitempty"`     // error code
    Text     string `json:"msg,omitempty"`      // human-readable error
}
```

### 10.3 Message catalog

```
 CLIENT ──► SERVER                         SERVER ──► CLIENT
 ─────────────────────────────────         ──────────────────────────────────────────────
 hello   {name, version:1}                 welcome     {player_id}
 move    {cell: 0..8}                      waiting     {}
 requeue {}                                match_start {game_id, you, opponent, turn_timeout_ms}
 quit    {}                                state       {board, turn, last_move?}
                                           game_over   {result?, reason, board?}
                                             (no result on reason=shutdown; no board
                                              if the player wasn't in a game)
                                           error       {code, msg}

 error codes: bad_message, bad_version, handshake_required, not_your_turn,
              bad_cell, cell_taken, game_over, server_full
```

### 10.4 Codec

```go
type Decoder struct{ sc *bufio.Scanner }          // sc.Buffer(make([]byte, 512), 4096)
func NewDecoder(r io.Reader) *Decoder
func (d *Decoder) Decode() (Msg, error)            // ErrLineTooLong, ErrBadJSON, io.EOF

type Encoder struct{ w *bufio.Writer }
func NewEncoder(w io.Writer) *Encoder
func (e *Encoder) Encode(m Msg) error              // json.Marshal + '\n' + Flush
```

Both Go binaries use the same package, so the protocol can't drift between them. The web app's copy is checked by tests against real server output.

---

## 11. Component: Clients

There are two clients. Neither checks rules: the server's `error` and `game_over` are what count.

### 11.1 Go bot client

Files: `internal/client/client.go`, `bot.go`, `cmd/client/main.go`

```
 cmd/client  -n 100 -games 3
   │
   ├─ for i in 1..N: go client.Play(ctx, Options{Name: "bot-i", Games: 3, ...})
   │
   │    Play (one bot, one TCP connection)
   │    ┌───────────────────────────────────────────────────────────────────┐
   │    │ readMessages goroutine: dec.Decode() → chan Msg (closed on EOF)   │
   │    │                                                                   │
   │    │ loop: select { m := <-msgs  |  <-ctx.Done() → send quit, return } │
   │    │   match_start → remember my mark                                  │
   │    │   state, my turn → (optional -delay) → ChooseMove → send move     │
   │    │   game_over → record result; requeue, or quit after G games       │
   │    │   error server_full / shutdown / EOF → return a clear error       │
   │    └───────────────────────────────────────────────────────────────────┘
   │
   └─ wait all → one line per bot (unless -quiet) +
      "clients=100 done=100 cancelled=0 failed=0 results=300 win=… lose=… draw=… elapsed=…"
```

- **Strategy** (`ChooseMove`, a pure function): win now > block the opponent's win > center > random corner > random cell. It tries moves on a copy of the board (`Board` is an array, so copying is free). Two of these bots always draw, so `-random` (random legal moves) is there to make demos produce wins and losses.
- **Exit codes:** `0` all bots finished (or Ctrl-C), `1` any bot failed (no server, connection lost, server full), `2` bad flags.
- `make demo-1 / demo-2 / demo-10 / demo-100` run it against a running server.

### 11.2 Web app

Files: `web/lib/*`, `web/components/*`, `web/app/page.tsx`

```
 ┌───────────────────────────── browser tab ─────────────────────────────┐
 │                                                                        │
 │  components (draw only)          lib (plain TypeScript, unit tested)   │
 │  ┌────────────────────┐         ┌────────────────────────────────────┐ │
 │  │ Game               │ state   │ game.ts   gameReducer(state, event)│ │
 │  │  ├ NameForm        │◄────────│           pure: same input, same   │ │
 │  │  ├ BoardGrid       │         │           output; never touches    │ │
 │  │  ├ TurnTimer       │ actions │           the network or the clock │ │
 │  │  ├ NoticeToast     │────────►│ useGame.ts  useReducer + socket ref│ │
 │  │  └ Score, Button   │         │ socket.ts   WebSocket: hello on    │ │
 │  └────────────────────┘         │             open, parse each line  │ │
 │                                 │ protocol.ts types, parse, encode   │ │
 │                                 │ board.ts    winningLine, freeCells │ │
 │                                 └──────────────────┬─────────────────┘ │
 └────────────────────────────────────────────────────┼───────────────────┘
                                                      │ WebSocket
                                                      ▼
                                             server :7778/ws
```

Screens are phases of one state machine:

```
   idle ──Play──► connecting ──welcome/waiting──► waiting ──match_start──► playing ──game_over──► over
    ▲                                                ▲                                            │
    │ Cancel / Leave / Change name                   └──────────────── Play again ────────────────┘
    │
  closed ◄── server_full / shutdown / rejected / connection lost (from any phase)
```

- **Logic stays out of React.** The reducer and socket code are plain TypeScript, so they're tested in Node, including against the real Go binary.
- **The reducer stays pure:** the hook stamps each message with its arrival time (`at`), which the reducer stores for the turn countdown instead of reading the clock.
- The board only accepts clicks on our turn and while no move is in flight; keys 1–9 also play. The final move is worked out from the `game_over` board (which has no `last_move`) to highlight it.
- Server errors (`cell_taken`, ...) show as a short toast; the player keeps their turn, exactly like the server says.

---

## 12. Sequence diagrams

### 12.1 Happy path: two clients, X wins

```
 Client A            Server: Player A    Matchmaker      Session #1      Player B        Client B
    │  TCP connect         │                 │                │               │               │
    │─────────────────────►│                 │                │               │               │
    │ hello{name:"ann"}    │                 │                │               │               │
    │─────────────────────►│                 │                │               │               │
    │ welcome{player_id:1} │                 │                │               │               │
    │◄─────────────────────│  join(A)        │                │               │               │
    │                      │────────────────►│ queue:[A]      │               │               │
    │ waiting              │                 │                │               │               │
    │◄─────────────────────────────────────── │                │               │               │
    │                      │                 │                │               │  connect,hello│
    │                      │                 │                │               │◄──────────────│
    │                      │                 │   join(B)      │   welcome{2}  │──────────────►│
    │                      │                 │◄───────────────────────────────│               │
    │                      │                 │ pair(A,B) ────►│ go run        │               │
    │ match_start{you:X, opponent:"bob"}     │                │ match_start{you:O,"ann"}      │
    │◄────────────────────────────────────────────────────────│──────────────────────────────►│
    │ state{board:".........",turn:X}        │                │  state{...}                   │
    │◄────────────────────────────────────────────────────────│──────────────────────────────►│
    │ move{cell:4}         │                 │                │               │               │
    │──────────────────────│────────────────────────────────►│ g.Move(X,4)   │               │
    │ state{"....X....",turn:O,last:4}       │                │ state{...}                    │
    │◄────────────────────────────────────────────────────────│──────────────────────────────►│
    │                      │                 │                │    move{cell:0}               │
    │                      │                 │                │◄──────────────────────────────│
    │                 ...    alternate moves until X completes a line   ...                   │
    │ game_over{win,line}  │                 │                │ game_over{lose,line}          │
    │◄────────────────────────────────────────────────────────│──────────────────────────────►│
    │ quit                 │                 │                │               │  requeue      │
    │─────────────────────►│ Close           │    join(B)     │               │◄──────────────│
    │                      │                 │◄───────────────────────────────│               │
    │                      │                 │ queue:[B]      │ session ends  │  waiting      │
    │                      │                 │───────────────────────────────────────────────►│
```

### 12.2 Opponent disconnects mid-game

```
 Client A          Session #1                 Player B                  Client B
    │                  │                          │                         │
    │                  │                          │◄──── TCP RST / EOF ─────│ (killed)
    │                  │                          │ readLoop err → Close()  │
    │                  │◄──── <-B.done fires ─────│ done closed             │
    │                  │ finish(winner=A, "opponent_left")                  │
    │ game_over{win, opponent_left}               │                         │
    │◄─────────────────│                          │                         │
    │                  │ A → POST_GAME; B already CLOSED                    │
```

### 12.3 Turn timeout

```
 Client A (X)       Session #1                              Client B (O)
    │ state{turn:O}    │  timer.Reset(TurnTimeout)               │
    │◄─────────────────│────────────────────────────────────────►│
    │                  │          ... 30 s, nothing from B ...    │
    │                  │◄── timer.C fires                         │
    │ game_over{win, timeout}       game_over{lose, timeout}      │
    │◄─────────────────│────────────────────────────────────────►│
```

### 12.4 Invalid move

```
 Client A (X)       Session #1
    │ move{cell:4}     │   g.Move(X,4) → ErrOccupied
    │─────────────────►│
    │ error{cell_taken}│   turn stays X, timer NOT reset
    │◄─────────────────│
    │ move{cell:5}     │   ok → broadcast state, turn = O
    │─────────────────►│
```

---

## 13. Failure handling matrix

| # | Situation | Detected by | Result |
|---|---|---|---|
| 1 | Only one client connected | matchmaker queue | `waiting`; waits until a peer arrives or idle timeout |
| 2 | No `hello` within `HandshakeTimeout` | `handle` select timer | `error{handshake_required}` and close |
| 3 | Wrong protocol version | `handle` | `error{bad_version}` and close |
| 4 | Malformed JSON / line > 4 KiB | Decoder in readLoop | best-effort `error{bad_message}`, close |
| 5 | Disconnect while queued | `onClose` → `leave`; also checked when popping | removed from queue, never paired |
| 6 | Disconnect during a game | Session `<-p.Done()` | opponent gets `game_over{win, opponent_left}` |
| 7 | Both disconnect at once | Session (first `done` wins) | session ends, nothing sent, no leak |
| 8 | Player doesn't move | turn timer | `game_over{timeout}`, the other player wins |
| 9 | Move out of turn | Session reads `oth.In()` | `error{not_your_turn}` |
| 10 | Occupied / out-of-range cell | `game.Move` | `error{cell_taken / bad_cell}`, same turn |
| 11 | Client never reads (slow consumer) | `Send` finds `out` full / write deadline | close that client; its opponent wins by `opponent_left` |
| 12 | Client floods messages | readLoop finds `in` full | close that client |
| 13 | Half-open TCP (peer vanished) | read `IdleTimeout` / write deadline | treated as a disconnect |
| 14 | Too many connections | accept loop vs `MaxConns` | `error{server_full}`, close |
| 15 | Accept error (e.g. EMFILE) | accept loop | exponential backoff, keep running |
| 16 | Server SIGINT/SIGTERM | `signal.NotifyContext` | graceful shutdown (§14) |
| 17 | Server dies (client side) | bot: reader EOF; web: socket `onclose` | bot returns `ErrConnectionLost`, exit 1; web shows "Lost the connection" + Reconnect |
| 18 | Browser on an unknown website opens `/ws` | origin check in the upgrader | HTTP 403, no connection |

---

## 14. Graceful shutdown

```
  SIGINT / SIGTERM
        │
        ▼
  ctx cancelled (signal.NotifyContext)
        │
        ├──► listener.Close()            → accept loop returns, no new conns
        │
        ├──► Matchmaker: <-ctx.Done()
        │       each queued player: Send(game_over{reason:shutdown}); Close()
        │
        ├──► every Session: <-ctx.Done()
        │       both players: Send(game_over{reason:shutdown}); Close()
        │
        ├──► handshakes in progress: ctx.Done → Close()
        │
        ▼
  wait (sessions.Wait + conns.Wait)  ──── done ────► exit 0
        │
        └── ShutdownGrace (e.g. 5 s) exceeded → force-close remaining conns, exit 1
```

Writers drain their `out` buffer within `WriteTimeout` after `done`, so clients receive the `shutdown` notice before the socket closes.

---

## 15. Configuration

### Server (`cmd/server`)

| Flag | Default | Purpose |
|---|---|---|
| `-addr` | `:7777` | TCP listen address |
| `-ws-addr` | `:7778` (`""` = off) | WebSocket listen address (`GET /ws`) |
| `-ws-origins` | `localhost:3000,127.0.0.1:3000` | browser origins allowed on `/ws` (`*` patterns allowed) |
| `-turn-timeout` | `30s` | time a player has to move |
| `-handshake-timeout` | `10s` | time to send `hello` |
| `-idle-timeout` | `2m` | read deadline per message |
| `-write-timeout` | `5s` | write deadline per message |
| `-post-game-timeout` | `60s` | time to send `requeue` after a game |
| `-max-conns` | `10000` | connection cap |
| `-shutdown-grace` | `5s` | graceful shutdown limit |
| `-stats-interval` | `10s` (`0` = off) | periodic counters log |
| `-log-level` | `info` | `debug` logs each message |

### Bot client (`cmd/client`)

| Flag | Default | Purpose |
|---|---|---|
| `-addr` | `localhost:7777` | server TCP address |
| `-name` | `bot` | name; with `-n > 1` bots are `bot-1`, `bot-2`, ... |
| `-n` | `1` | how many bot clients to run at once |
| `-games` | `1` | games per bot (`0` = until Ctrl-C) |
| `-delay` | `0` | pause before each move, to make games watchable |
| `-random` | `false` | random legal moves instead of the strategy |
| `-quiet` | `false` | print only the summary line |

### Web app (`web/`)

| Setting | Default | Purpose |
|---|---|---|
| `NEXT_PUBLIC_SERVER_URL` | `ws://localhost:7778/ws` | the server's WebSocket URL (read at build/dev time) |

---

## 16. Testing architecture

```
 ┌────────────────────────── go test -race ./...  (make test) ──────────────┐
 │                                                                           │
 │  internal/game        table tests: 8 lines × 2 marks, draw, last-cell     │
 │                       win, every error, rejected moves change nothing     │
 │                                                                           │
 │  internal/protocol    encode/decode round trip, cell=0 kept by *int,      │
 │                       line-too-long, bad JSON, EOF mid-line               │
 │                                                                           │
 │  internal/server      unit: Player (net.Pipe: slow client, flood, idle,   │
 │                       drain on close), Matchmaker (FIFO, dead players)    │
 │                       integration: real server on 127.0.0.1:0 (TCP+WS),  │
 │                       short timeouts, scripted test clients:              │
 │     ├─ full games: X wins, O wins, draw, win on the 9th move              │
 │     ├─ every invalid move → right error code, same turn                   │
 │     ├─ disconnect / quit / both leave / turn timeout                      │
 │     ├─ requeue → second game; post-game timeout                           │
 │     ├─ WebSocket: handshake, WS vs TCP game, origins, server_full         │
 │     ├─ shutdown (+ grace force-close), server_full, accept backoff, stats │
 │     ├─ every row of the failure matrix (failure_matrix_test.go)           │
 │     ├─ 100 clients at once → 50 games, wins == losses                     │
 │     └─ goleak: no goroutine left running after the package's tests        │
 │                                                                           │
 │  internal/client      strategy (takes wins, blocks, center, corners),     │
 │                       10 bots × 3 games against the real server, cancel,  │
 │                       shutdown, server_full, no server                    │
 │  cmd/client           run(): 100 clients, flags, exit codes, Ctrl-C       │
 └───────────────────────────────────────────────────────────────────────────┘

 ┌────────────────────────── web: pnpm check / pnpm e2e ─────────────────────┐
 │  lib/*.test.ts        protocol parsing (real server lines), board, the    │
 │                       reducer (sequences from §12), socket (fake socket)  │
 │  lib/socket.int.test  socket + reducer against the real Go binary         │
 │  e2e/game.spec.ts     Playwright, real Chromium + Next.js + Go server:    │
 │                       two people play and play again; person vs Go bot    │
 │                       with the keyboard; leaving gives the opponent a win │
 └───────────────────────────────────────────────────────────────────────────┘

 Manual / demo:  make run-server, then make demo-100 (watch the stats log)
```

---

## 17. Limits and scaling beyond one instance

The task specifies a single server instance. This design handles thousands of concurrent clients on one machine. The per-connection cost is two goroutines (about 8 KiB of stack each) plus small buffers.

The design would change in these ways if it had to run on multiple nodes (not implemented):

```
              ┌──────────── L4 load balancer ────────────┐
              ▼                     ▼                    ▼
        server node 1         server node 2        server node 3
              │                     │                    │
              └────── shared matchmaking queue ──────────┘
                     (Redis list / NATS JetStream)
              pairs are assigned to a node; the other player's node relays
              messages over pub/sub (or both clients are redirected to the game's node)
```

Other likely additions: reconnect with a resume token (keep a seat open for N seconds instead of forfeiting immediately), TLS (`tls.Listen`, `wss://`), a `/metrics` endpoint for Prometheus, ratings and per-player stats, spectators, and a keep-alive ping so a browser waiting in the queue isn't dropped by the idle timeout.
