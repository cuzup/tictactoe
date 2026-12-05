import type { Mark } from "@/lib/protocol";

interface BoardGridProps {
  board: string; // 9 characters of "X", "O", "."
  canPlay: boolean; // whether clicking an empty cell sends a move
  onPick(cell: number): void;
  lastMove?: number | null; // gets a subtle ring
  winningLine?: readonly number[] | null; // gets a green background
}

/**
 * BoardGrid draws the 3×3 board as nine buttons. Only empty cells are
 * clickable, and only when canPlay is true. Each button says what it is
 * for screen readers ("Cell 5, empty"), and shows its keyboard number
 * (1–9) faintly while it can be played.
 *
 * Example: <BoardGrid board="X...O...." canPlay onPick={move} lastMove={4} />
 */
export default function BoardGrid({ board, canPlay, onPick, lastMove = null, winningLine = null }: BoardGridProps) {
  return (
    <div role="grid" aria-label="Board" className="grid grid-cols-3 gap-2 rounded-2xl bg-zinc-200 p-2 dark:bg-zinc-800">
      {Array.from({ length: 9 }, (_, i) => {
        const c = board[i];
        const mark: Mark | null = c === "X" || c === "O" ? c : null;
        const clickable = canPlay && mark === null;
        const winning = winningLine?.includes(i) ?? false;
        return (
          <button
            key={i}
            type="button"
            data-cell={i}
            aria-label={`Cell ${i + 1}, ${mark ?? "empty"}${winning ? ", winning line" : ""}`}
            disabled={!clickable}
            onClick={() => onPick(i)}
            className={[
              // Only the background animates: a new mark appears in its final colour at once.
              "relative flex size-20 items-center justify-center rounded-xl text-5xl font-bold transition-[background-color] sm:size-24",
              winning ? "bg-emerald-200 dark:bg-emerald-700/60" : "bg-white dark:bg-zinc-900",
              clickable ? "cursor-pointer hover:bg-zinc-100 dark:hover:bg-zinc-700" : "cursor-default",
              lastMove === i ? "ring-2 ring-amber-400 ring-inset" : "",
              mark === "X" ? "text-sky-600 dark:text-sky-400" : mark === "O" ? "text-rose-600 dark:text-rose-400" : "",
            ].join(" ")}
          >
            {mark}
            {clickable && (
              <span aria-hidden className="absolute right-1.5 bottom-1 text-xs font-normal text-zinc-300 dark:text-zinc-600">
                {i + 1}
              </span>
            )}
          </button>
        );
      })}
    </div>
  );
}
