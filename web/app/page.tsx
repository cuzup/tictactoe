import DebugGame from "@/components/DebugGame";

/**
 * Home is the only page. For now it shows the debug view of the game
 * connection; the real game screens replace it in the next step.
 *
 * Example: GET / → name box, board buttons, raw state
 */
export default function Home() {
  return (
    <main className="flex flex-1 flex-col items-center justify-center gap-4 p-6">
      <h1 className="text-4xl font-bold tracking-tight">Tic-tac-toe</h1>
      <DebugGame />
    </main>
  );
}
