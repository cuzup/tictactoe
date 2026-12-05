"use client";

import { useEffect, useState } from "react";
import { type GameState, turnSecondsLeft } from "@/lib/game";

/**
 * TurnTimer shows how many seconds are left for the current move, and
 * turns red in the last 5 seconds. It re-renders a few times a second
 * using its own clock; the game state only says when the turn began.
 *
 * Example: <TurnTimer state={state} /> → "18s"
 */
export default function TurnTimer({ state }: { state: GameState }) {
  const [now, setNow] = useState(() => state.turnStartedAt ?? 0);

  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 250);
    return () => clearInterval(id);
  }, []);

  const left = turnSecondsLeft(state, Math.max(now, state.turnStartedAt ?? 0));
  if (left === null) return null;
  return (
    <span
      aria-label={`${left} seconds left`}
      className={`tabular-nums text-sm ${left <= 5 ? "font-semibold text-rose-600" : "text-zinc-500"}`}
    >
      {left}s
    </span>
  );
}
