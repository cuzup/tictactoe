import Game from "@/components/Game";

/**
 * Home is the only page: a title and the game.
 *
 * Example: GET / → "Tic-tac-toe" and the name form
 */
export default function Home() {
  return (
    <main className="flex flex-1 flex-col items-center justify-center gap-8 p-4 sm:p-6">
      <h1 className="text-4xl font-bold tracking-tight">Tic-tac-toe</h1>
      <Game />
    </main>
  );
}
