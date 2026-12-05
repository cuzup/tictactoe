import { describe, expect, it } from "vitest";
import { type GameEvent, type GameState, gameReducer, initialState, isMyTurn, statusText } from "@/lib/game";
import { parseServerMsg } from "@/lib/protocol";

/**
 * play feeds a list of events into the reducer, starting from initialState
 * (or the given state), and returns the final state. Strings are treated
 * as raw server lines, exactly as they arrive from the Go server.
 *
 * Example: play(["connect:ann", '{"type":"waiting"}']) → phase "waiting"
 */
function play(events: (GameEvent | string)[], from: GameState = initialState): GameState {
  return events.reduce<GameState>((s, e) => {
    if (typeof e !== "string") return gameReducer(s, e);
    if (e.startsWith("connect:")) return gameReducer(s, { kind: "connect", name: e.slice(8) });
    const msg = parseServerMsg(e);
    if (!msg) throw new Error(`bad test line ${e}`);
    return gameReducer(s, { kind: "server", msg });
  }, from);
}

// The opening of a game where we are X against bob (architecture.md §12.1).
const START_AS_X = [
  "connect:ann",
  '{"type":"welcome","player_id":1}',
  '{"type":"waiting"}',
  '{"type":"match_start","game_id":1,"you":"X","opponent":"bob"}',
  '{"type":"state","board":".........","turn":"X"}',
];

describe("gameReducer", () => {
  // Example: connect → welcome → waiting → match_start → state → our turn
  it("goes from connecting to our first turn", () => {
    let s = play(["connect:ann"]);
    expect(s.phase).toBe("connecting");
    expect(statusText(s)).toBe("Connecting…");

    s = play(START_AS_X.slice(1, 3), s);
    expect(s.phase).toBe("waiting");
    expect(s.playerId).toBe(1);

    s = play(START_AS_X.slice(3), s);
    expect(s).toMatchObject({ phase: "playing", me: "X", opponent: "bob", turn: "X", board: "........." });
    expect(isMyTurn(s)).toBe(true);
    expect(statusText(s)).toBe("Your turn");
  });

  // Example: move_sent 4 → board locked; state → opponent's turn
  it("locks the board while a move is on its way", () => {
    let s = play([...START_AS_X, { kind: "move_sent", cell: 4 }]);
    expect(isMyTurn(s)).toBe(false);
    expect(statusText(s)).toBe("Sending your move…");

    s = play(['{"type":"state","board":"....X....","turn":"O","last_move":4}'], s);
    expect(s).toMatchObject({ board: "....X....", turn: "O", lastMove: 4, pendingMove: null });
    expect(statusText(s)).toBe("bob is thinking…");
  });

  // Example: error cell_taken → notice shown, still our turn
  it("shows a server error and keeps our turn", () => {
    let s = play([...START_AS_X, { kind: "move_sent", cell: 9 }, '{"type":"error","code":"bad_cell","msg":"cell 9"}']);
    expect(s.notice).toMatchObject({ code: "bad_cell", seq: 1 });
    expect(isMyTurn(s)).toBe(true);

    s = play(['{"type":"error","code":"bad_cell","msg":"cell 9"}'], s);
    expect(s.notice?.seq).toBe(2); // same error again still counts as new
  });

  // Example: game_over win/line → "over", score 1-0-0
  it("records a finished game and the score", () => {
    const s = play([...START_AS_X, '{"type":"game_over","board":"XXXOO....","result":"win","reason":"line"}']);
    expect(s).toMatchObject({ phase: "over", result: "win", reason: "line", board: "XXXOO....", turn: null });
    expect(s.score).toEqual({ wins: 1, losses: 0, draws: 0 });
    expect(statusText(s)).toBe("You win!");
  });

  // Example: each way a game can end has its own message
  it("explains every ending", () => {
    const cases: [string, string][] = [
      ['{"type":"game_over","board":"XXXOO....","result":"lose","reason":"line"}', "You lose. bob got three in a row."],
      ['{"type":"game_over","board":"XOXXOOOXX","result":"draw","reason":"draw"}', "It's a draw."],
      ['{"type":"game_over","board":".........","result":"win","reason":"opponent_left"}', "You win: bob left the game."],
      ['{"type":"game_over","board":".........","result":"win","reason":"timeout"}', "You win: bob ran out of time."],
      ['{"type":"game_over","board":".........","result":"lose","reason":"timeout"}', "You lose: you ran out of time."],
    ];
    for (const [line, text] of cases) {
      expect(statusText(play([...START_AS_X, line])), line).toBe(text);
    }
  });

  // Example: game over → play again → waiting → new match with a fresh board
  it("starts a fresh game after play again, keeping the score", () => {
    let s = play([...START_AS_X, '{"type":"game_over","board":"XXXOO....","result":"win","reason":"line"}']);
    s = play([{ kind: "requeue_sent" }], s);
    expect(s.phase).toBe("waiting");

    s = play(['{"type":"match_start","game_id":2,"you":"O","opponent":"cid"}'], s);
    expect(s).toMatchObject({ phase: "playing", gameId: 2, me: "O", opponent: "cid", board: ".........", result: null });
    expect(isMyTurn(s)).toBe(false); // X starts, we're O
    expect(s.score.wins).toBe(1);
  });

  // Example: game_over{shutdown} → closed, reason shutdown
  it("handles the server shutting down", () => {
    const s = play([...START_AS_X, '{"type":"game_over","board":"....X....","reason":"shutdown"}', { kind: "closed" }]);
    expect(s).toMatchObject({ phase: "closed", closedReason: "shutdown", board: "....X...." });
    expect(statusText(s)).toBe("The server is shutting down.");
  });

  // Example: error server_full → closed, reason server_full (not "lost")
  it("handles a full server", () => {
    const s = play(["connect:ann", '{"type":"error","code":"server_full","msg":"full"}', { kind: "closed" }]);
    expect(s).toMatchObject({ phase: "closed", closedReason: "server_full" });
  });

  // Example: bad_version → closed, reason rejected
  it("handles being rejected at the handshake", () => {
    const s = play(["connect:ann", '{"type":"error","code":"bad_version","msg":"use 1"}']);
    expect(s).toMatchObject({ phase: "closed", closedReason: "rejected" });
  });

  // Example: socket closes mid-game → closed, reason connection_lost
  it("notices a lost connection", () => {
    const s = play([...START_AS_X, { kind: "closed" }]);
    expect(s).toMatchObject({ phase: "closed", closedReason: "connection_lost" });
  });

  // Example: leave → closed "left"; the socket's own close afterwards changes nothing
  it("keeps the reason when we leave on purpose", () => {
    const s = play([...START_AS_X, { kind: "left" }, { kind: "closed" }]);
    expect(s).toMatchObject({ phase: "closed", closedReason: "left" });
  });

  // Example: reset → back to idle, name and score kept
  it("resets to the name screen keeping name and score", () => {
    let s = play([...START_AS_X, '{"type":"game_over","board":"XXXOO....","result":"win","reason":"line"}', { kind: "left" }]);
    s = gameReducer(s, { kind: "reset" });
    expect(s).toMatchObject({ phase: "idle", name: "ann", score: { wins: 1, losses: 0, draws: 0 }, closedReason: null });
  });

  // Example: a "closed" before connecting (idle) is ignored
  it("ignores a close while idle", () => {
    expect(gameReducer(initialState, { kind: "closed" })).toBe(initialState);
  });
});
