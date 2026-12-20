// Starts "runnel serve" on a temporary copy of examples/hello, so that end-to-end tests
// can change and save files without touching the repository. Usage: node serve-copy.mjs <port>
// [--example=<name>] [--secret-key] [serve arguments…]; --example copies another example;
// --secret-key gives the local secret store a random key (RUNNEL_MASTER_KEY) in the
// configuration folder of the test (S39g2).
import { spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import { cpSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const port = process.argv[2];
if (!port) throw new Error("usage: node serve-copy.mjs <port> [--example=<name>] [--secret-key] [serve arguments…]");
const repo = fileURLToPath(new URL("../..", import.meta.url));
// --example=<name> copies examples/<name> instead of examples/hello.
const example = process.argv.slice(3).find((a) => a.startsWith("--example="))?.slice("--example=".length) ?? "hello";
const dir = mkdtempSync(join(tmpdir(), "runnel-e2e-"));
cpSync(join(repo, "examples", example), dir, { recursive: true });

const binary = join(repo, "bin", process.platform === "win32" ? "runnel.exe" : "runnel");
// The run history (ADR 0026) goes to a folder of the copy that the explorer hides.
// Approvals of plugins (S52b1) go to a configuration folder of the test, not to that of the user.
const config = mkdtempSync(join(tmpdir(), "runnel-e2e-config-"));
// The local secret store (S39d) lives there too: XDG_CONFIG_HOME, on Windows LOCALAPPDATA.
const env = { ...process.env, XDG_CONFIG_HOME: config, APPDATA: config, LOCALAPPDATA: config };
const args = process.argv.slice(3);
if (args.includes("--secret-key")) env.RUNNEL_MASTER_KEY = randomBytes(32).toString("base64");
const extra = args.filter((a) => a !== "--secret-key" && !a.startsWith("--example="));
// Without --templates-url the catalog is off: the tests do not ask the one on the internet.
if (!extra.includes("--templates-url")) extra.push("--templates-url", "off");
const server = spawn(binary, ["serve", dir, "--port", port, "--history-dir", join(dir, ".history"), ...extra], { stdio: "inherit", env });
const stop = () => server.kill("SIGINT");
process.on("SIGINT", stop);
process.on("SIGTERM", stop);
server.on("exit", (code) => {
  rmSync(dir, { recursive: true, force: true });
  rmSync(config, { recursive: true, force: true });
  process.exit(code ?? 0);
});
