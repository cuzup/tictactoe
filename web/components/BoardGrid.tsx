import type { Mark } from "@/lib/protocol";

interface BoardGridProps {
  board: string; // 9 characters of "X", "O", "."
  canPlay: boolean; // whether clicking an empty cell sends a move
  onPick(cell: number): void;
}

/**
 * BoardGrid draws the 3×3 board as nine buttons. Only empty cells are
 * clickable, and only when canPlay is true. Each button says what it is
 * for screen readers ("Cell 5, empty").
 *
 * Example: <BoardGrid board="X...O...." canPlay onPick={move} />
 */
export default function BoardGrid({ board, canPlay, onPick }: BoardGridProps) {
  return (
    <div role="grid" aria-label="Board" className="grid grid-cols-3 gap-2 rounded-2xl bg-zinc-200 p-2 dark:bg-zinc-800">
      {Array.from({ length: 9 }, (_, i) => {
        const c = board[i];
        const mark: Mark | null = c === "X" || c === "O" ? c : null;
        const clickable = canPlay && mark === null;
        return (
          <button
            key={i}
            type="button"
            data-cell={i}
            aria-label={`Cell ${i + 1}, ${mark ?? "empty"}`}
            disabled={!clickable}
            onClick={() => onPick(i)}
            className={[
              "flex size-20 items-center justify-center rounded-xl bg-white text-5xl font-bold sm:size-24 dark:bg-zinc-900",
              clickable ? "cursor-pointer hover:bg-zinc-100 dark:hover:bg-zinc-700" : "cursor-default",
              mark === "X" ? "text-sky-600 dark:text-sky-400" : "text-rose-600 dark:text-rose-400",
            ].join(" ")}
          >
            {mark}
          </button>
        );
      })}
    </div>
  );
}
