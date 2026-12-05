import { serverUrl } from "@/lib/config";

/**
 * Home is the only page. For now it's a placeholder that shows which
 * server the game will connect to; the game screens replace it later.
 *
 * Example: GET / → "Tic-tac-toe" heading and "ws://localhost:7778/ws"
 */
export default function Home() {
  return (
    <main className="flex flex-1 flex-col items-center justify-center gap-4 p-6">
      <h1 className="text-4xl font-bold tracking-tight">Tic-tac-toe</h1>
      <p className="text-zinc-600 dark:text-zinc-400">
        Online multiplayer, coming soon. Server:{" "}
        <code className="rounded bg-zinc-100 px-1.5 py-0.5 font-mono text-sm dark:bg-zinc-800">
          {serverUrl()}
        </code>
      </p>
    </main>
  );
}
