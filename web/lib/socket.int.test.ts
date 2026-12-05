// Integration test: the real Go server + the real client code (socket.ts
// and the game reducer), minus React. Needs `make build` first.
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { freeCells, parseBoard } from "@/lib/board";
import { type GameState, gameReducer, initialState, isMyTurn } from "@/lib/game";
import { move, quit } from "@/lib/protocol";
import { type GameSocket, openGameSocket } from "@/lib/socket";
import { type GoServer, hasServerBinary, startGoServer } from "@/lib/testing/goServer";

/**
 * Player is one simple automatic client: a socket plus the reducer, and it
 * plays the first free cell whenever it's its turn.
 */
interface Player {
  state: GameState;
  sock: GameSocket;
  /** Resolves once the state matches pred. Example: await p.until((s) => s.phase === "over") */
  until(pred: (s: GameState) => boolean): Promise<GameState>;
}

/**
 * joinAsBot connects a player that moves automatically, using the same
 * code path a browser would.
 *
 * Example: const ann = joinAsBot(srv.wsUrl, "ann")
 */
function joinAsBot(url: string, name: string): Player {
  const waiters: [(s: GameState) => boolean, (s: GameState) => void][] = [];
  const p = { state: gameReducer(initialState, { kind: "connect", name }) } as Player;

  const update = (next: GameState) => {
    p.state = next;
    if (isMyTurn(next)) {
      const cell = freeCells(parseBoard(next.board))[0];
      p.sock.send(move(cell));
      p.state = gameReducer(p.state, { kind: "move_sent", cell });
    }
    for (const [pred, resolve] of [...waiters]) {
      if (pred(p.state)) {
        waiters.splice(waiters.findIndex((w) => w[1] === resolve), 1);
        resolve(p.state);
      }
    }
  };

  p.sock = openGameSocket(url, name, {
    onMessage: (msg) => update(gameReducer(p.state, { kind: "server", msg })),
    onClose: () => update(gameReducer(p.state, { kind: "closed" })),
  });
  p.until = (pred) =>
    pred(p.state) ? Promise.resolve(p.state) : new Promise((resolve) => waiters.push([pred, resolve]));
  return p;
}

describe.skipIf(!hasServerBinary())("against the real Go server (make build)", () => {
  let srv: GoServer;
  beforeAll(async () => {
    srv = await startGoServer();
  });
  afterAll(async () => {
    await srv?.stop();
  });

  // Example: ann and bob connect → both get a result, and the results agree
  it("two web clients play a whole game", async () => {
    const ann = joinAsBot(srv.wsUrl, "ann");
    await ann.until((s) => s.phase === "waiting");
    const bob = joinAsBot(srv.wsUrl, "bob");

    const [a, b] = await Promise.all([ann.until((s) => s.phase === "over"), bob.until((s) => s.phase === "over")]);
    expect(a.opponent).toBe("bob");
    expect(b.opponent).toBe("ann");
    expect(a.board).toBe(b.board);
    expect([a.result, b.result].sort()).toEqual(a.result === "draw" ? ["draw", "draw"] : ["lose", "win"]);

    ann.sock.send(quit());
    bob.sock.send(quit());
    await Promise.all([ann.until((s) => s.phase === "closed"), bob.until((s) => s.phase === "closed")]);
  });

  // Example: server stops while ann waits → closed with reason "shutdown"
  it("hears about a server shutdown", async () => {
    const own = await startGoServer();
    const ann = joinAsBot(own.wsUrl, "ann");
    await ann.until((s) => s.phase === "waiting");
    await own.stop();
    const s = await ann.until((st) => st.phase === "closed");
    expect(s.closedReason).toBe("shutdown");
  });
});
