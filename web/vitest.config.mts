import { fileURLToPath } from "node:url";
import { defineConfig } from "vitest/config";

// Unit tests for the pure TypeScript in lib/ (protocol parsing, board
// helpers, the game reducer). They run in Node: no browser needed.
export default defineConfig({
  resolve: {
    // Same "@/..." import alias as tsconfig.json, e.g. "@/lib/protocol".
    alias: { "@": fileURLToPath(new URL(".", import.meta.url)) },
  },
  test: {
    include: ["lib/**/*.test.ts", "components/**/*.test.{ts,tsx}"],
  },
});
