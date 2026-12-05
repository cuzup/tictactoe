import { defineConfig, devices } from "@playwright/test";

// Ports used only by the end-to-end tests, so they don't clash with a
// server you're running by hand on 7777/7778/3000.
export const E2E = {
  tcpAddr: "127.0.0.1:17777",
  wsUrl: "ws://127.0.0.1:17778/ws",
  appPort: 3100,
};

/**
 * End-to-end tests: real Chromium, the real Next.js app and the real Go
 * server. Playwright starts both servers before the tests and stops them
 * after. The tests share one game server, so they run one at a time:
 * otherwise players from different tests would be matched together.
 */
export default defineConfig({
  testDir: "./e2e",
  fullyParallel: false,
  workers: 1,
  timeout: 30_000,
  reporter: [["list"]],
  use: {
    baseURL: `http://localhost:${E2E.appPort}`,
    viewport: { width: 420, height: 800 },
  },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"], viewport: { width: 420, height: 800 } } }],
  webServer: [
    {
      // Builds the Go binaries (needs Go 1.24 on PATH), then runs the server.
      command: `make -C .. build && ../bin/server -addr ${E2E.tcpAddr} -ws-addr 127.0.0.1:17778 -ws-origins localhost:${E2E.appPort} -stats-interval 0`,
      port: 17777,
      reuseExistingServer: false,
      timeout: 120_000,
      gracefulShutdown: { signal: "SIGINT", timeout: 5_000 },
    },
    {
      command: `pnpm dev --port ${E2E.appPort}`,
      url: `http://localhost:${E2E.appPort}`,
      env: { NEXT_PUBLIC_SERVER_URL: E2E.wsUrl },
      reuseExistingServer: false,
      timeout: 120_000,
    },
  ],
});
