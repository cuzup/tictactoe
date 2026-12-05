import type { ErrorCode, Mark, Reason, Result, ServerMsg } from "@/lib/protocol";

/**
 * Which screen we're on. The connection moves through these in order,
 * and can end in "closed" from anywhere:
 *
 *   idle ─► connecting ─► waiting ─► playing ─► over ─┐
 *                            ▲                        │ play again
 *                            └────────────────────────┘
 */
export type Phase = "idle" | "connecting" | "waiting" | "playing" | "over" | "closed";

/** Why the connection ended, for the "closed" screen. */
export type ClosedReason = "left" | "server_full" | "shutdown" | "rejected" | "connection_lost";

/** A server error to show briefly. seq changes every time, so the same error twice still shows twice. */
export interface Notice {
  code: ErrorCode;
  msg: string;
  seq: number;
}

export interface GameState {
  phase: Phase;
  name: string;
  playerId: number | null;

  gameId: number | null;
  me: Mark | null;
  opponent: string | null;
  board: string; // 9 characters of "X", "O", "."
  turn: Mark | null;
  lastMove: number | null;
  pendingMove: number | null; // sent, waiting for the server's answer
  turnTimeoutMs: number | null; // how long each move may take, from match_start
  turnStartedAt: number | null; // when the current turn began (ms since epoch), for the countdown

  result: Result | null; // of the last finished game
  reason: Reason | null;
  score: { wins: number; losses: number; draws: number }; // this visit

  notice: Notice | null;
  closedReason: ClosedReason | null;
  closedText: string;
}

/** Everything that can happen, from the user, the server or the socket. */
export type GameEvent =
  | { kind: "connect"; name: string } // user pressed Play
  | { kind: "server"; msg: ServerMsg; at?: number } // a message arrived; at = Date.now() when it did
  | { kind: "move_sent"; cell: number }
  | { kind: "requeue_sent" } // user pressed Play again
  | { kind: "left" } // user pressed Leave
  | { kind: "closed" } // the socket closed, for whatever reason
  | { kind: "reset" }; // back to the name screen

export const EMPTY_BOARD = ".........";

/** The state before anything has happened. */
export const initialState: GameState = {
  phase: "idle",
  name: "",
  playerId: null,
  gameId: null,
  me: null,
  opponent: null,
  board: EMPTY_BOARD,
  turn: null,
  lastMove: null,
  pendingMove: null,
  turnTimeoutMs: null,
  turnStartedAt: null,
  result: null,
  reason: null,
  score: { wins: 0, losses: 0, draws: 0 },
  notice: null,
  closedReason: null,
  closedText: "",
};

/**
 * gameReducer is the whole client logic as one pure function: given the
 * current state and something that happened, it returns the new state. It
 * never changes the old state and never talks to the network, so every
 * case can be tested with plain objects.
 *
 * Example:
 *
 *   let s = gameReducer(initialState, { kind: "connect", name: "ann" }) // phase "connecting"
 *   s = gameReducer(s, { kind: "server", msg: { type: "waiting" } })     // phase "waiting"
 */
export function gameReducer(state: GameState, event: GameEvent): GameState {
  switch (event.kind) {
    case "connect":
      return { ...initialState, phase: "connecting", name: event.name, score: state.score };

    case "server":
      return onServer(state, event.msg, event.at ?? null);

    case "move_sent":
      return { ...state, pendingMove: event.cell };

    case "requeue_sent":
      return { ...state, phase: "waiting", result: null, reason: null, notice: null };

    case "left":
      return closed(state, "left", "You left the game.");

    case "closed":
      // If we already know why (left, server_full, shutdown...), keep it.
      if (state.phase === "closed" || state.phase === "idle") return state;
      return closed(state, "connection_lost", "Lost the connection to the server.");

    case "reset":
      return { ...initialState, name: state.name, score: state.score };
  }
}

/**
 * onServer applies one server message. at is when it arrived; the reducer
 * doesn't read the clock itself so it stays pure (same input, same output).
 *
 * Example:
 *
 *   onServer(s, { type: "state", board: "....X....", turn: "O", last_move: 4 }, now)
 *   // → board updated, O to move, last move highlighted at 4, O's clock starts at now
 */
function onServer(state: GameState, msg: ServerMsg, at: number | null): GameState {
  switch (msg.type) {
    case "welcome":
      return { ...state, playerId: msg.player_id };

    case "waiting":
      return { ...state, phase: "waiting" };

    case "match_start":
      return {
        ...state,
        phase: "playing",
        gameId: msg.game_id,
        me: msg.you,
        opponent: msg.opponent,
        board: EMPTY_BOARD,
        turn: "X",
        lastMove: null,
        pendingMove: null,
        turnTimeoutMs: msg.turn_timeout_ms ?? null,
        turnStartedAt: at,
        result: null,
        reason: null,
        notice: null,
      };

    case "state":
      // The server restarts the turn clock only when the turn changes
      // hands, so only then do we restart ours.
      return {
        ...state,
        board: msg.board,
        turn: msg.turn,
        lastMove: msg.last_move ?? null,
        pendingMove: null,
        turnStartedAt: msg.turn !== state.turn || state.turnStartedAt === null ? at : state.turnStartedAt,
      };

    case "game_over": {
      const board = msg.board ?? state.board;
      if (msg.reason === "shutdown" || !msg.result) {
        return { ...closed(state, "shutdown", "The server is shutting down."), board };
      }
      const score = { ...state.score };
      if (msg.result === "win") score.wins++;
      else if (msg.result === "lose") score.losses++;
      else score.draws++;
      return {
        ...state,
        phase: "over",
        board,
        lastMove: newMarkAt(state.board, board) ?? state.lastMove,
        result: msg.result,
        reason: msg.reason,
        turn: null,
        pendingMove: null,
        turnStartedAt: null,
        score,
      };
    }

    case "error":
      switch (msg.code) {
        case "server_full":
          return closed(state, "server_full", "The server is full. Try again in a moment.");
        case "bad_version":
        case "handshake_required":
          return closed(state, "rejected", `The server refused the connection: ${msg.msg}`);
        default:
          return {
            ...state,
            pendingMove: null,
            notice: { code: msg.code, msg: msg.msg, seq: (state.notice?.seq ?? 0) + 1 },
          };
      }
  }
}

/**
 * newMarkAt finds the square that was empty before and has a mark now.
 * game_over carries the final board but no last_move, so this recovers
 * the winning move for highlighting.
 *
 * Example: newMarkAt("XX.OO....", "XXXOO....") → 2
 */
export function newMarkAt(before: string, after: string): number | null {
  for (let i = 0; i < 9; i++) {
    if (before[i] === "." && after[i] !== undefined && after[i] !== ".") return i;
  }
  return null;
}

/**
 * closed moves to the "closed" screen with a reason and a message.
 *
 * Example: closed(s, "left", "You left the game.") → phase "closed"
 */
function closed(state: GameState, reason: ClosedReason, text: string): GameState {
  return { ...state, phase: "closed", closedReason: reason, closedText: text, turn: null, pendingMove: null };
}

/**
 * turnSecondsLeft is the countdown shown during a game: whole seconds left
 * for the current move, or null when there's no clock to show.
 *
 * Example: 30s turn started 12.3s ago → 18
 */
export function turnSecondsLeft(s: GameState, now: number): number | null {
  if (s.phase !== "playing" || s.turnTimeoutMs === null || s.turnStartedAt === null) return null;
  return Math.max(0, Math.ceil((s.turnStartedAt + s.turnTimeoutMs - now) / 1000));
}

/**
 * noticeText turns a server error into a short, friendly sentence.
 *
 * Example: noticeText({ code: "cell_taken", ... }) → "That square is already taken."
 */
export function noticeText(n: Notice): string {
  switch (n.code) {
    case "cell_taken":
      return "That square is already taken.";
    case "bad_cell":
      return "That isn't a square on the board.";
    case "not_your_turn":
      return "Wait for your turn.";
    case "game_over":
      return "This game is already over.";
    default:
      return n.msg || "The server didn't accept that.";
  }
}

/**
 * isMyTurn says whether the board should accept a click right now: we're
 * playing, it's our turn, and we're not already waiting for a reply.
 *
 * Example: playing as X, turn "X", nothing pending → true
 */
export function isMyTurn(s: GameState): boolean {
  return s.phase === "playing" && s.me !== null && s.turn === s.me && s.pendingMove === null;
}

/**
 * statusText is the one-line message above the board.
 *
 * Example:
 *
 *   waiting                       → "Waiting for an opponent…"
 *   playing, my turn              → "Your turn"
 *   playing, their turn           → "bob is thinking…"
 *   over, win by opponent_left    → "You win: bob left the game."
 */
export function statusText(s: GameState): string {
  switch (s.phase) {
    case "idle":
      return "Enter a name to play.";
    case "connecting":
      return "Connecting…";
    case "waiting":
      return "Waiting for an opponent…";
    case "playing":
      if (s.pendingMove !== null) return "Sending your move…";
      return s.turn === s.me ? "Your turn" : `${s.opponent ?? "Opponent"} is thinking…`;
    case "over":
      return resultText(s);
    case "closed":
      return s.closedText;
  }
}

/**
 * resultText explains how the last game ended, from our side.
 *
 * Example: result "lose", reason "timeout" → "You lose: you ran out of time."
 */
export function resultText(s: GameState): string {
  const opp = s.opponent ?? "Your opponent";
  switch (s.result) {
    case "draw":
      return "It's a draw.";
    case "win":
      if (s.reason === "opponent_left") return `You win: ${opp} left the game.`;
      if (s.reason === "timeout") return `You win: ${opp} ran out of time.`;
      return "You win!";
    case "lose":
      if (s.reason === "timeout") return "You lose: you ran out of time.";
      return `You lose. ${opp} got three in a row.`;
    default:
      return "";
  }
}
