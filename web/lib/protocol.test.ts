import { describe, expect, it } from "vitest";
import { encode, hello, move, parseServerMsg, quit, requeue, splitLines } from "@/lib/protocol";

describe("parseServerMsg", () => {
  // Every line here is exactly what the Go server sends (taken from its
  // tests and a real game), so client and server can't silently drift.
  // Example: '{"type":"waiting"}' → { type: "waiting" }
  it("parses every server message", () => {
    const cases: [string, unknown][] = [
      ['{"type":"welcome","player_id":1}', { type: "welcome", player_id: 1 }],
      ['{"type":"waiting"}', { type: "waiting" }],
      [
        '{"type":"match_start","game_id":3,"you":"X","opponent":"bob","turn_timeout_ms":30000}',
        { type: "match_start", game_id: 3, you: "X", opponent: "bob", turn_timeout_ms: 30000 },
      ],
      [
        '{"type":"match_start","game_id":3,"you":"O","opponent":"bob"}',
        { type: "match_start", game_id: 3, you: "O", opponent: "bob" },
      ],
      ['{"type":"state","board":".........","turn":"X"}', { type: "state", board: ".........", turn: "X" }],
      [
        '{"type":"state","board":"X........","turn":"O","last_move":0}',
        { type: "state", board: "X........", turn: "O", last_move: 0 },
      ],
      [
        '{"type":"game_over","board":"XXXOO....","result":"win","reason":"line"}',
        { type: "game_over", board: "XXXOO....", result: "win", reason: "line" },
      ],
      [
        '{"type":"game_over","board":".........","reason":"shutdown"}',
        { type: "game_over", board: ".........", reason: "shutdown" },
      ],
      ['{"type":"game_over","reason":"shutdown"}', { type: "game_over", reason: "shutdown" }],
      [
        '{"type":"error","code":"cell_taken","msg":"cell 4: game: cell already taken"}',
        { type: "error", code: "cell_taken", msg: "cell 4: game: cell already taken" },
      ],
      [
        '{"type":"error","code":"server_full","msg":"server is full, try again later"}',
        { type: "error", code: "server_full", msg: "server is full, try again later" },
      ],
    ];
    for (const [line, want] of cases) {
      expect(parseServerMsg(line), line).toEqual(want);
    }
  });

  // Checks broken or unexpected input gives null instead of a bad object.
  // Example: '{"type":"state","board":"XO","turn":"X"}' → null
  it("rejects anything off-protocol", () => {
    const bad = [
      "",
      "not json",
      "null",
      "42",
      '["welcome"]',
      '{"type":"dance"}',
      '{"type":"welcome"}',
      '{"type":"match_start","game_id":1,"you":"Z","opponent":"bob"}',
      '{"type":"state","board":"XO","turn":"X"}',
      '{"type":"state","board":".........","turn":"x"}',
      '{"type":"state","board":".........","turn":"X","last_move":9}',
      '{"type":"game_over","result":"win","reason":"bored"}',
      '{"type":"game_over","result":"maybe","reason":"line"}',
      '{"type":"error","code":"oops","msg":"?"}',
    ];
    for (const line of bad) {
      expect(parseServerMsg(line), line).toBeNull();
    }
  });
});

describe("encode and builders", () => {
  // Checks the exact text sent, matching the Go server's expectations.
  // Example: encode(move(0)) → '{"type":"move","cell":0}\n'
  it("encodes client messages as JSON lines", () => {
    expect(encode(hello("ann"))).toBe('{"type":"hello","name":"ann","version":1}\n');
    expect(encode(move(0))).toBe('{"type":"move","cell":0}\n');
    expect(encode(requeue())).toBe('{"type":"requeue"}\n');
    expect(encode(quit())).toBe('{"type":"quit"}\n');
  });
});

describe("splitLines", () => {
  // Checks one chunk can hold several lines and blank lines are dropped.
  // Example: 'a\n\nb\n' → ["a", "b"]
  it("splits and drops blanks", () => {
    expect(splitLines('{"type":"waiting"}\n')).toEqual(['{"type":"waiting"}']);
    expect(splitLines("a\n\n  \nb\n")).toEqual(["a", "b"]);
    expect(splitLines("")).toEqual([]);
  });
});
