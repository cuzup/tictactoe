import { describe, expect, it, vi } from "vitest";
import type { ServerMsg } from "@/lib/protocol";
import { move } from "@/lib/protocol";
import { type SocketLike, openGameSocket } from "@/lib/socket";

/**
 * FakeSocket stands in for a browser WebSocket: the test decides when it
 * "opens", what the "server" says, and checks what was sent.
 *
 * Example:
 *
 *   const fake = new FakeSocket();
 *   fake.open();                       // triggers onopen
 *   fake.receive('{"type":"waiting"}') // triggers onmessage
 */
class FakeSocket implements SocketLike {
  readyState = 0;
  sent: string[] = [];
  onopen: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;

  /** Simulates the connection opening. Example: fake.open() */
  open() {
    this.readyState = 1;
    this.onopen?.(new Event("open"));
  }
  /** Simulates a frame from the server. Example: fake.receive('{"type":"waiting"}\n') */
  receive(data: string) {
    this.onmessage?.({ data } as MessageEvent);
  }
  /** Records what the client sends. Example: send('{"type":"quit"}\n') */
  send(data: string) {
    this.sent.push(data);
  }
  /** Simulates the connection ending. Example: fake.close() */
  close() {
    this.readyState = 3;
    this.onclose?.({ code: 1000 } as CloseEvent);
  }
}

/**
 * connect opens a game socket on a fresh FakeSocket and records what the
 * handlers receive.
 *
 * Example: const { fake, got, sock } = connect() // then fake.open()
 */
function connect() {
  const fake = new FakeSocket();
  const got: ServerMsg[] = [];
  const onClose = vi.fn();
  const sock = openGameSocket("ws://test/ws", "ann", { onMessage: (m) => got.push(m), onClose }, () => fake);
  return { fake, got, onClose, sock };
}

describe("openGameSocket", () => {
  // Example: open → hello{name:"ann", version:1} is sent first
  it("says hello as soon as it opens", () => {
    const { fake } = connect();
    expect(fake.sent).toEqual([]);
    fake.open();
    expect(fake.sent).toEqual(['{"type":"hello","name":"ann","version":1}\n']);
  });

  // Example: one frame with two lines → two messages, junk skipped
  it("parses each line and skips junk", () => {
    const { fake, got } = connect();
    vi.spyOn(console, "warn").mockImplementation(() => {});
    fake.open();
    fake.receive('{"type":"welcome","player_id":1}\n{"type":"waiting"}\n');
    fake.receive("garbage\n");
    expect(got).toEqual([{ type: "welcome", player_id: 1 }, { type: "waiting" }]);
  });

  // Example: send before open is dropped; after open it goes out as a JSON line
  it("only sends on an open socket", () => {
    const { fake, sock } = connect();
    sock.send(move(4));
    expect(fake.sent).toEqual([]);
    fake.open();
    sock.send(move(4));
    expect(fake.sent.at(-1)).toBe('{"type":"move","cell":4}\n');
  });

  // Example: close → onClose runs exactly once
  it("reports the close once", () => {
    const { fake, onClose, sock } = connect();
    fake.open();
    sock.close();
    fake.close();
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  // Example: new WebSocket("nonsense") throws → onClose (asynchronously)
  it("treats a socket that can't be created as closed", async () => {
    const onClose = vi.fn();
    openGameSocket("bad", "ann", { onMessage: () => {}, onClose }, () => {
      throw new SyntaxError("bad url");
    });
    expect(onClose).not.toHaveBeenCalled();
    await Promise.resolve();
    expect(onClose).toHaveBeenCalledTimes(1);
  });
});
