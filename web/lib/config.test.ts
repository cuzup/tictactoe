import { describe, expect, it } from "vitest";
import { DEFAULT_SERVER_URL, serverUrl } from "@/lib/config";

describe("serverUrl", () => {
  // Checks the fallback when nothing is configured.
  // Example: serverUrl(undefined) → "ws://localhost:7778/ws"
  it("defaults to the local server", () => {
    expect(serverUrl(undefined)).toBe(DEFAULT_SERVER_URL);
    expect(serverUrl("")).toBe(DEFAULT_SERVER_URL);
    expect(serverUrl("   ")).toBe(DEFAULT_SERVER_URL);
  });

  // Checks a configured URL wins, with stray spaces removed.
  // Example: serverUrl(" wss://x/ws ") → "wss://x/ws"
  it("uses the configured URL", () => {
    expect(serverUrl(" wss://ttt.example.com/ws ")).toBe("wss://ttt.example.com/ws");
  });
});
