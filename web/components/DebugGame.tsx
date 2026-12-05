"use client";

import { useState } from "react";
import { isMyTurn } from "@/lib/game";
import { useGame } from "@/lib/useGame";

/**
 * DebugGame is a bare-bones screen for checking useGame works: a name
 * box, nine buttons, and the raw state. The real screens replace it.
 *
 * Example: type "ann", press Connect, click cells when it's your turn
 */
export default function DebugGame() {
  const { state, connect, move, playAgain, leave } = useGame();
  const [name, setName] = useState("ann");
  const canMove = isMyTurn(state);

  return (
    <div className="flex flex-col gap-4 font-mono text-sm">
      <div className="flex gap-2">
        <input className="rounded border px-2 py-1" value={name} onChange={(e) => setName(e.target.value)} />
        <button className="rounded border px-3 py-1" onClick={() => connect(name)}>
          Connect
        </button>
        <button className="rounded border px-3 py-1" onClick={playAgain} disabled={state.phase !== "over"}>
          Play again
        </button>
        <button className="rounded border px-3 py-1" onClick={leave}>
          Leave
        </button>
      </div>
      <div className="grid w-40 grid-cols-3 gap-1">
        {state.board.split("").map((c, i) => (
          <button
            key={i}
            data-cell={i}
            className="h-12 rounded border text-lg disabled:opacity-60"
            disabled={!canMove || c !== "."}
            onClick={() => move(i)}
          >
            {c === "." ? "" : c}
          </button>
        ))}
      </div>
      <pre className="rounded bg-zinc-100 p-3 dark:bg-zinc-900">{JSON.stringify(state, null, 2)}</pre>
    </div>
  );
}
