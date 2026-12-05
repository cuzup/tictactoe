// The wire protocol, mirrored from internal/protocol/messages.go. Each
// message is one JSON object; the server ends each one with "\n".

/** Protocol version sent in hello. The server refuses any other. */
export const PROTOCOL_VERSION = 1;

export type Mark = "X" | "O";
export type Result = "win" | "lose" | "draw";
export type Reason = "line" | "draw" | "opponent_left" | "timeout" | "shutdown";
export type ErrorCode =
  | "bad_message"
  | "bad_version"
  | "handshake_required"
  | "not_your_turn"
  | "bad_cell"
  | "cell_taken"
  | "game_over"
  | "server_full";

/** Every message the server can send. `type` tells them apart. */
export type ServerMsg =
  | { type: "welcome"; player_id: number }
  | { type: "waiting" }
  // turn_timeout_ms: how long each move may take (older servers leave it out)
  | { type: "match_start"; game_id: number; you: Mark; opponent: string; turn_timeout_ms?: number }
  | { type: "state"; board: string; turn: Mark; last_move?: number }
  // result is missing on a shutdown (nobody won); board is missing when
  // the player wasn't in a game.
  | { type: "game_over"; result?: Result; reason: Reason; board?: string }
  | { type: "error"; code: ErrorCode; msg: string };

/** Every message the client can send. */
export type ClientMsg =
  | { type: "hello"; name: string; version: number }
  | { type: "move"; cell: number }
  | { type: "requeue" }
  | { type: "quit" };

const RESULTS: readonly string[] = ["win", "lose", "draw"];
const REASONS: readonly string[] = ["line", "draw", "opponent_left", "timeout", "shutdown"];
const ERROR_CODES: readonly string[] = [
  "bad_message",
  "bad_version",
  "handshake_required",
  "not_your_turn",
  "bad_cell",
  "cell_taken",
  "game_over",
  "server_full",
];

/**
 * isBoardString checks a board is exactly 9 of "X", "O" or ".".
 *
 * Example: isBoardString("X.O.X....") → true, isBoardString("XO") → false
 */
export function isBoardString(v: unknown): v is string {
  return typeof v === "string" && /^[XO.]{9}$/.test(v);
}

/**
 * isMark checks a value is "X" or "O".
 *
 * Example: isMark("X") → true, isMark("x") → false
 */
export function isMark(v: unknown): v is Mark {
  return v === "X" || v === "O";
}

/**
 * isCell checks a value is a whole number from 0 to 8.
 *
 * Example: isCell(4) → true, isCell(9) → false, isCell("4") → false
 */
function isCell(v: unknown): v is number {
  return Number.isInteger(v) && (v as number) >= 0 && (v as number) <= 8;
}

/**
 * parseServerMsg turns one line from the server into a typed message. The
 * server is trusted, but the network isn't a type system: anything that
 * doesn't match the protocol gives null instead of a half-valid object.
 *
 * Example:
 *
 *   parseServerMsg('{"type":"welcome","player_id":7}') → { type: "welcome", player_id: 7 }
 *   parseServerMsg('{"type":"state","board":"XO"}')    → null (bad board, no turn)
 *   parseServerMsg("not json")                         → null
 */
export function parseServerMsg(line: string): ServerMsg | null {
  let v: unknown;
  try {
    v = JSON.parse(line);
  } catch {
    return null;
  }
  if (typeof v !== "object" || v === null) return null;
  const m = v as Record<string, unknown>;

  switch (m.type) {
    case "welcome":
      return typeof m.player_id === "number" ? { type: "welcome", player_id: m.player_id } : null;
    case "waiting":
      return { type: "waiting" };
    case "match_start": {
      if (typeof m.game_id !== "number" || !isMark(m.you) || typeof m.opponent !== "string") return null;
      const msg: ServerMsg = { type: "match_start", game_id: m.game_id, you: m.you, opponent: m.opponent };
      if (typeof m.turn_timeout_ms === "number" && m.turn_timeout_ms > 0) msg.turn_timeout_ms = m.turn_timeout_ms;
      return msg;
    }
    case "state":
      if (!isBoardString(m.board) || !isMark(m.turn)) return null;
      if (m.last_move !== undefined && !isCell(m.last_move)) return null;
      return m.last_move === undefined
        ? { type: "state", board: m.board, turn: m.turn }
        : { type: "state", board: m.board, turn: m.turn, last_move: m.last_move };
    case "game_over": {
      if (typeof m.reason !== "string" || !REASONS.includes(m.reason)) return null;
      if (m.result !== undefined && (typeof m.result !== "string" || !RESULTS.includes(m.result))) return null;
      if (m.board !== undefined && !isBoardString(m.board)) return null;
      const msg: ServerMsg = { type: "game_over", reason: m.reason as Reason };
      if (m.result !== undefined) msg.result = m.result as Result;
      if (m.board !== undefined) msg.board = m.board;
      return msg;
    }
    case "error":
      return typeof m.code === "string" && ERROR_CODES.includes(m.code)
        ? { type: "error", code: m.code as ErrorCode, msg: typeof m.msg === "string" ? m.msg : "" }
        : null;
    default:
      return null;
  }
}

/**
 * splitLines cuts a chunk of text from the socket into complete lines. The
 * server sends one message per WebSocket frame, but splitting on "\n" keeps
 * us correct even if a frame ever carries several, and skips blank lines.
 *
 * Example: splitLines('{"type":"waiting"}\n') → ['{"type":"waiting"}']
 */
export function splitLines(chunk: string): string[] {
  return chunk.split("\n").filter((line) => line.trim() !== "");
}

/**
 * encode turns a client message into the text to send: JSON plus "\n",
 * the same framing as over TCP.
 *
 * Example: encode({ type: "move", cell: 4 }) → '{"type":"move","cell":4}\n'
 */
export function encode(msg: ClientMsg): string {
  return JSON.stringify(msg) + "\n";
}

/**
 * hello builds the first message: who we are and which protocol we speak.
 *
 * Example: hello("ann") → { type: "hello", name: "ann", version: 1 }
 */
export function hello(name: string): ClientMsg {
  return { type: "hello", name, version: PROTOCOL_VERSION };
}

/**
 * move builds a move for a cell 0..8.
 *
 * Example: move(0) → { type: "move", cell: 0 }
 */
export function move(cell: number): ClientMsg {
  return { type: "move", cell };
}

/** requeue asks for another game after one ends. Example: requeue() → { type: "requeue" } */
export const requeue = (): ClientMsg => ({ type: "requeue" });

/** quit leaves (and forfeits a game in progress). Example: quit() → { type: "quit" } */
export const quit = (): ClientMsg => ({ type: "quit" });
