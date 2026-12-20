import { spawn, type ChildProcess } from "node:child_process";
import { cpSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { test as base } from "@playwright/test";

// Tests that change and save files of examples/hello run against a server of their own
// worker, on a copy of its own (#795): before, the files of 35 specs ran in parallel against one
// server on one copy, and the runs, step data and files of one could disturb another.
// Within a worker the files run one after the other; each leaves the copy as it found it.
//
// The server is set up like e2e/serve-copy.mjs: run history in the copy, plugin approvals and
// the local secret store in a configuration folder of the test, no template catalog. Its log
// goes with a failed test (attachment "server log"), the lines written during that test.

const repo = fileURLToPath(new URL("../..", import.meta.url));
const binary = join(repo, "bin", process.platform === "win32" ? "runnel.exe" : "runnel");
/** First port of the servers of the workers; worker n uses firstPort + n. */
const firstPort = 7410;

interface CopyServer {
  url: string;
  /** The log of the server so far. */
  log: string[];
}

async function start(port: number): Promise<{ server: CopyServer; stop: () => Promise<void> }> {
  const dir = mkdtempSync(join(tmpdir(), "runnel-e2e-"));
  cpSync(join(repo, "examples", "hello"), dir, { recursive: true });
  const config = mkdtempSync(join(tmpdir(), "runnel-e2e-config-"));
  const env = { ...process.env, XDG_CONFIG_HOME: config, APPDATA: config, LOCALAPPDATA: config };
  const args = ["serve", dir, "--port", String(port), "--history-dir", join(dir, ".history"), "--templates-url", "off"];
  const proc: ChildProcess = spawn(binary, args, { stdio: ["ignore", "pipe", "pipe"], env });
  const log: string[] = [];
  const keep = (chunk: Buffer) => log.push(...chunk.toString().split(/\r?\n/).filter((l) => l !== ""));
  proc.stdout?.on("data", keep);
  proc.stderr?.on("data", keep);
  const exited = new Promise<void>((resolve) => proc.on("exit", () => resolve()));
  const remove = () => {
    // Windows releases the files of the process a moment after it ends.
    for (const d of [dir, config]) rmSync(d, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
  };
  const stop = async () => {
    if (proc.exitCode === null) {
      proc.kill(process.platform === "win32" ? undefined : "SIGINT");
      await Promise.race([exited, new Promise((r) => setTimeout(r, 10_000))]);
    }
    remove();
  };

  const url = `http://127.0.0.1:${port}`;
  for (const until = Date.now() + 30_000; ; ) {
    if (proc.exitCode !== null) {
      remove();
      throw new Error(`runnel serve on port ${port} ended with ${proc.exitCode}:\n${log.join("\n")}`);
    }
    try {
      if ((await fetch(`${url}/api/v1/version`)).ok) break;
    } catch {
      // not listening yet
    }
    if (Date.now() > until) {
      await stop();
      throw new Error(`runnel serve on port ${port} did not start within 30 s:\n${log.join("\n")}`);
    }
    await new Promise((r) => setTimeout(r, 100));
  }
  return { server: { url, log }, stop };
}

export const test = base.extend<{ serverLog: void }, { copyServer: CopyServer }>({
  copyServer: [
    // Playwright reads the fixtures a fixture needs from this pattern; this one needs none.
    // oxlint-disable-next-line no-empty-pattern
    async ({}, provide, workerInfo) => {
      const { server, stop } = await start(firstPort + workerInfo.parallelIndex);
      await provide(server);
      await stop();
    },
    { scope: "worker" },
  ],
  baseURL: async ({ copyServer }, provide) => provide(copyServer.url),
  serverLog: [
    async ({ copyServer }, provide, testInfo) => {
      const from = copyServer.log.length;
      await provide();
      if (testInfo.status !== testInfo.expectedStatus) {
        await testInfo.attach("server log", { body: copyServer.log.slice(from).join("\n"), contentType: "text/plain" });
      }
    },
    { auto: true },
  ],
});

export { expect } from "@playwright/test";
