interface ScoreProps {
  wins: number;
  losses: number;
  draws: number;
}

/**
 * Score shows this visit's tally of results.
 *
 * Example: <Score wins={2} losses={1} draws={0} /> → "2 W · 1 L · 0 D"
 */
export default function Score({ wins, losses, draws }: ScoreProps) {
  return (
    <p aria-label="Score" className="text-sm tabular-nums text-zinc-500">
      {wins} W · {losses} L · {draws} D
    </p>
  );
}
