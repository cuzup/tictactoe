import { type ClientMsg, type ServerMsg, encode, hello, parseServerMsg, splitLines } from "@/lib/protocol";

/** The part of the browser WebSocket API we use, so tests can pass a fake. */
export interface SocketLike {
  readonly readyState: number;
  onopen: ((ev: Event) => void) | null;
  onmessage: ((ev: MessageEvent) => void) | null;
  onclose: ((ev: CloseEvent) => void) | null;
  onerror: ((ev: Event) => void) | null;
  send(data: string): void;
  close(code?: number): void;
}

/** What the caller wants to hear about. */
export interface SocketHandlers {
  onMessage(msg: ServerMsg): void;
  onClose(): void;
}

/** A live connection: send messages, or hang up. */
export interface GameSocket {
  send(msg: ClientMsg): void;
  close(): void;
}

/** WebSocket.OPEN, spelled out so this file also works where WebSocket isn't defined. */
const OPEN = 1;

/**
 * openGameSocket connects to the game server and does the handshake: as
 * soon as the socket opens it sends hello with our name. Every line the
 * server sends is parsed and handed to onMessage; lines that aren't valid
 * protocol are skipped (and logged). onClose runs once, however the
 * connection ends (server closed it, network dropped, close() called).
 *
 * Example:
 *
 *   const sock = openGameSocket("ws://localhost:7778/ws", "ann", {
 *     onMessage: (m) => console.log(m.type), // "welcome", "waiting", ...
 *     onClose: () => console.log("gone"),
 *   });
 *   sock.send(move(4));
 */
export function openGameSocket(
  url: string,
  name: string,
  handlers: SocketHandlers,
  makeSocket: (url: string) => SocketLike = (u) => new WebSocket(u),
): GameSocket {
  let ws: SocketLike;
  let closedOnce = false;
  const fireClose = () => {
    if (closedOnce) return;
    closedOnce = true;
    handlers.onClose();
  };

  try {
    ws = makeSocket(url);
  } catch {
    // e.g. a malformed URL: report it like any failed connection, but
    // after the caller has its handle, as a real socket would.
    queueMicrotask(fireClose);
    return { send: () => {}, close: () => {} };
  }

  ws.onopen = () => ws.send(encode(hello(name)));
  ws.onmessage = (ev) => {
    for (const line of splitLines(String(ev.data))) {
      const msg = parseServerMsg(line);
      if (msg) handlers.onMessage(msg);
      else console.warn("ignoring unexpected message from server:", line);
    }
  };
  ws.onerror = () => {}; // an error is always followed by close; handle it there
  ws.onclose = fireClose;

  return {
    send(msg) {
      if (ws.readyState === OPEN) ws.send(encode(msg));
    },
    close() {
      ws.close(1000);
    },
  };
}
