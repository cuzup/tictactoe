"use client";

import { useEffect } from "react";
import BoardGrid from "@/components/BoardGrid";
import Button from "@/components/Button";
import NameForm from "@/components/NameForm";
import NoticeToast from "@/components/NoticeToast";
import Score from "@/components/Score";
import TurnTimer from "@/components/TurnTimer";
import { parseBoard, winningLine } from "@/lib/board";
import { type ClosedReason, isMyTurn, statusText } from "@/lib/game";
import { useGame } from "@/lib/useGame";

/** Extra help on the "closed" screen, by reason. */
const CLOSED_HINTS: Partial<Record<ClosedReason, string>> = {
  connection_lost: "Check that the server is running (make run-server), then reconnect.",
  shutdown: "Reconnect once it's back up.",
  server_full: "Lots of people are playing. Try again in a moment.",
};

/**
 * Game is the whole app: it picks the screen from the connection's phase.
 *
 *   idle                → name form
 *   connecting/waiting  → "waiting for an opponent" + Cancel
 *   playing/over        → players, board, and Play again / Leave when over
 *   closed              → why, with Reconnect / Change name
 *
 * Leaving on purpose (Cancel, Leave) goes straight back to the name form;
 * the "closed" screen is only for connections that ended on their own.
 *
 * Example: <Game /> on the home page
 */
export default function Game() {
  const { state, connect, move, playAgain, leave, reset } = useGame();
  const status = statusText(state);
  const canPlay = isMyTurn(state);

  /**
   * leaveToStart quits the connection and returns to the name form.
   *
   * Example: pressing Cancel while waiting → name form, score kept
   */
  function leaveToStart() {
    leave();
    reset();
  }

  // Keys 1–9 play the matching square (reading order), when it's our turn.
  useEffect(() => {
    if (!canPlay) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.metaKey || e.altKey || !/^[1-9]$/.test(e.key)) return;
      const cell = Number(e.key) - 1;
      if (state.board[cell] === ".") move(cell);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [canPlay, state.board, move]);

  // Show "Your turn" in the tab title, so a background tab tells you.
  useEffect(() => {
    document.title = canPlay ? "● Your turn · Tic-tac-toe" : "Tic-tac-toe";
  }, [canPlay]);

  if (state.phase === "idle") {
    return (
      <Screen>
        <p className="text-center text-zinc-600 dark:text-zinc-400">
          Play against whoever connects next: a person or a bot.
        </p>
        <NameForm initialName={state.name} onSubmit={connect} />
        {state.score.wins + state.score.losses + state.score.draws > 0 && <Score {...state.score} />}
      </Screen>
    );
  }

  if (state.phase === "connecting" || state.phase === "waiting") {
    return (
      <Screen>
        <div className="size-10 animate-spin rounded-full border-4 border-zinc-300 border-t-sky-600" aria-hidden />
        <p role="status" className="text-lg">
          {status}
        </p>
        <Button variant="secondary" onClick={leaveToStart}>
          Cancel
        </Button>
      </Screen>
    );
  }

  if (state.phase === "closed") {
    const hint = state.closedReason ? CLOSED_HINTS[state.closedReason] : undefined;
    return (
      <Screen>
        <p role="status" className="text-center text-lg">
          {status}
        </p>
        {hint && <p className="text-center text-sm text-zinc-500">{hint}</p>}
        <div className="flex gap-2">
          <Button onClick={() => connect(state.name)}>Reconnect</Button>
          <Button variant="secondary" onClick={reset}>
            Change name
          </Button>
        </div>
        <Score {...state.score} />
      </Screen>
    );
  }

  // playing or over
  const opponentMark = state.me === "X" ? "O" : "X";
  const line = state.phase === "over" ? winningLine(parseBoard(state.board)) : null;
  return (
    <Screen>
      <NoticeToast notice={state.notice} />

      <div className="flex w-full max-w-xs items-center justify-between text-sm">
        <PlayerTag name={state.name} mark={state.me} label="You" active={state.turn === state.me} />
        <span className="text-zinc-400">vs</span>
        <PlayerTag name={state.opponent ?? "?"} mark={opponentMark} label="Opponent" active={state.turn === opponentMark} />
      </div>

      <div className="flex min-h-7 items-baseline gap-3">
        <p role="status" className="text-lg font-medium">
          {status}
        </p>
        <TurnTimer state={state} />
      </div>

      <BoardGrid board={state.board} canPlay={canPlay} onPick={move} lastMove={state.lastMove} winningLine={line} />

      {state.phase === "over" ? (
        <div className="flex gap-2">
          <Button onClick={playAgain}>Play again</Button>
          <Button variant="secondary" onClick={leaveToStart}>
            Leave
          </Button>
        </div>
      ) : (
        <Button variant="secondary" onClick={leaveToStart} title="Leaving forfeits the game">
          Leave game
        </Button>
      )}
      <Score {...state.score} />
    </Screen>
  );
}

/**
 * Screen centres a column of content.
 *
 * Example: <Screen><p>Hi</p></Screen>
 */
function Screen({ children }: { children: React.ReactNode }) {
  return <section className="flex w-full flex-col items-center gap-5">{children}</section>;
}

interface PlayerTagProps {
  name: string;
  mark: string | null;
  label: string;
  active: boolean;
}

/**
 * PlayerTag shows one player's name and mark, highlighted on their turn.
 *
 * Example: <PlayerTag name="ann" mark="X" label="You" active />
 */
function PlayerTag({ name, mark, label, active }: PlayerTagProps) {
  return (
    <div
      aria-label={`${label}: ${name} (${mark})`}
      className={`flex items-center gap-2 rounded-full px-3 py-1 ${active ? "bg-sky-100 dark:bg-sky-900/40" : ""}`}
    >
      <span className={`font-bold ${mark === "X" ? "text-sky-600 dark:text-sky-400" : "text-rose-600 dark:text-rose-400"}`}>
        {mark}
      </span>
      <span className="max-w-28 truncate">{name}</span>
    </div>
  );
}
