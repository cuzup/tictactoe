// Test helper: runs the real Go server binary (../bin/server) on free
// ports so tests can talk to it. Build it first with `make build`.
import { type ChildProcess, spawn } from "node:child_process";
import { existsSync } from "node:fs";
import { fileURLToPath } from "node:url";

/** Path to the Go server binary built by `make build`. */
export const SERVER_BIN = fileURLToPath(new URL("../../../bin/server", import.meta.url));

/** A running server: its WebSocket URL, TCP address, and how to stop it. */
export interface GoServer {
  wsUrl: string;
  tcpAddr: string;
  stop(): Promise<void>;
}

/**
 * hasServerBinary says whether ../bin/server exists, so integration tests
 * can skip (with a hint) instead of failing when it hasn't been built.
 *
 * Example: hasServerBinary() → true after `make build`
 */
export function hasServerBinary(): boolean {
  return existsSync(SERVER_BIN);
}

/**
 * startGoServer starts the server on random free ports (port 0) and waits
 * until its log says both listeners are up, which is how we learn the
 * ports it picked. Extra flags are passed through.
 *
 * Example:
 *
 *   const srv = await startGoServer(["-turn-timeout", "2s"]);
 *   new WebSocket(srv.wsUrl); // "ws://127.0.0.1:41234/ws"
 *   await srv.stop();
 */
export function startGoServer(extraArgs: string[] = []): Promise<GoServer> {
  const args = ["-addr", "127.0.0.1:0", "-ws-addr", "127.0.0.1:0", "-stats-interval", "0", ...extraArgs];
  const proc: ChildProcess = spawn(SERVER_BIN, args, { stdio: ["ignore", "ignore", "pipe"] });

  return new Promise((resolve, reject) => {
    let log = "";
    let tcpAddr = "";
    let wsAddr = "";
    const timer = setTimeout(() => {
      proc.kill();
      reject(new Error(`server did not start in time:\n${log}`));
    }, 10_000);

    proc.on("error", (err) => {
      clearTimeout(timer);
      reject(err);
    });
    proc.stderr?.on("data", (chunk: Buffer) => {
      log += chunk.toString();
      tcpAddr ||= log.match(/msg=listening addr=(\S+) transport=tcp/)?.[1] ?? "";
      wsAddr ||= log.match(/msg=listening addr=(\S+) transport=websocket/)?.[1] ?? "";
      if (tcpAddr && wsAddr) {
        clearTimeout(timer);
        resolve({
          wsUrl: `ws://${wsAddr}/ws`,
          tcpAddr,
          stop: () => stopProcess(proc),
        });
      }
    });
  });
}

/**
 * stopProcess sends Ctrl-C (SIGINT), like a person stopping the server,
 * and waits for it to exit.
 *
 * Example: await stopProcess(proc)
 */
function stopProcess(proc: ChildProcess): Promise<void> {
  return new Promise((resolve) => {
    if (proc.exitCode !== null) return resolve();
    proc.once("exit", () => resolve());
    proc.kill("SIGINT");
  });
}
