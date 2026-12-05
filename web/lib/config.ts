/** Where the Go server's WebSocket endpoint lives when nothing is configured. */
export const DEFAULT_SERVER_URL = "ws://localhost:7778/ws";

/**
 * serverUrl returns the WebSocket URL of the game server. It reads
 * NEXT_PUBLIC_SERVER_URL (set at build/dev time) and falls back to the
 * local default. Blank values count as "not set".
 *
 * Example:
 *
 *   serverUrl()                                   // "ws://localhost:7778/ws"
 *   serverUrl("wss://ttt.example.com/ws")         // "wss://ttt.example.com/ws"
 *   serverUrl("   ")                              // "ws://localhost:7778/ws"
 */
export function serverUrl(configured = process.env.NEXT_PUBLIC_SERVER_URL): string {
  const url = configured?.trim();
  return url ? url : DEFAULT_SERVER_URL;
}
