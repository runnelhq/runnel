// Starts a template catalog of its own on this computer (http://127.0.0.1, ADR 0030 allows
// http only to the loopback) and "runnel serve" on a temporary copy of examples/hello with
// it (E32c1, e2e/templates.spec.ts). Usage: node serve-templates.mjs <port> [--no-catalog] [--empty]
// --no-catalog points the server at a port where nothing answers: the catalog cannot be
// reached and nothing is stored from an earlier visit. --empty starts with a project that has
// only project.yaml and two environments (E32c2). The local secret store gets a random key.
import { createHash, randomBytes } from "node:crypto";
import { spawn } from "node:child_process";
import { cpSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const port = process.argv[2] ?? "7386";
const noCatalog = process.argv.includes("--no-catalog");
const empty = process.argv.includes("--empty");
const repo = fileURLToPath(new URL("../..", import.meta.url));

// The templates: path in the folder of the template → content.
const templates = {
  weather: {
    name: "Weather",
    kind: "solution",
    description: "Reads the current weather for a place and logs it.",
    files: {
      "template.yaml": 'id: weather\nfiles:\n  - path: "{name}/{name}.connection.yaml"\n  - path: "{name}/{name}.workflow.yaml"\nvariables:\n  - name: WEATHER_URL\n    description: Base address of the API.\n    default: https://weather.example/v1/\n',
      "recipe.md": "# Weather\n\nReads the weather for a place.\n\n## Setup\n\nThe variable `WEATHER_URL` is the base address of the API.\n\n## Try it\n\nRun `{name}/{name}.workflow.yaml`.\n",
      "files/{name}/{name}.connection.yaml": "kind: Connection\napiVersion: runnel/v1\ntype: http\nwith:\n  baseUrl: ${WEATHER_URL}\n",
      "files/{name}/{name}.workflow.yaml":
        'kind: Workflow\napiVersion: runnel/v1\ndescription: Logs the weather\nactions:\n  - id: start\n    type: core.start\n  - id: report\n    type: core.log\n    with:\n      message: "Weather of {name}: {{ 1 + 1 }}"\nlinks:\n  - { from: start, to: report }\n',
    },
  },
  hooks: {
    name: "Webhook",
    kind: "solution",
    description: "Receives events with a signature and logs them.",
    files: {
      "template.yaml": 'id: hooks\nfiles:\n  - path: "{name}/{name}.trigger.yaml"\n  - path: "{name}/{name}.workflow.yaml"\n',
      "recipe.md": "# Webhook\n\nSet the secret `HOOK_SECRET`, then switch the trigger on.\n",
      "files/{name}/{name}.trigger.yaml":
        'kind: Trigger\napiVersion: runnel/v1\ntype: http\nenabled: false\nworkflow: "{name}"\nwith:\n  method: POST\n  path: /hooks/{name}\n  auth:\n    hmac:\n      secret: ${secret:HOOK_SECRET}\n      header: X-Signature\n',
      "files/{name}/{name}.workflow.yaml": "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - id: start\n    type: core.start\n",
    },
  },
  pack: {
    name: "Archive",
    kind: "workflow",
    description: "Packs the files of a day with a program.",
    files: {
      "template.yaml": 'id: pack\nfiles:\n  - path: "{name}/{name}.workflow.yaml"\n',
      "recipe.md": "# Archive\n",
      "files/{name}/{name}.workflow.yaml":
        "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - id: start\n    type: core.start\n  - id: zip\n    type: shell.run\n    with:\n      program: 7z\n      args: [a, out/{name}.zip]\nlinks:\n  - { from: start, to: zip }\n",
    },
  },
  // index.json names another SHA-256 for the workflow than the catalog serves.
  broken: {
    name: "Broken",
    kind: "solution",
    description: "Its files do not match index.json.",
    damaged: "files/{name}/{name}.workflow.yaml",
    files: {
      "template.yaml": 'id: broken\nfiles:\n  - path: "{name}/{name}.workflow.yaml"\n',
      "recipe.md": "# Broken\n",
      "files/{name}/{name}.workflow.yaml": "kind: Workflow\napiVersion: runnel/v1\nactions: []\n",
    },
  },
};

const sha = (s) => createHash("sha256").update(s).digest("hex");
const index = JSON.stringify({
  format: 1,
  templates: Object.entries(templates).map(([id, t]) => ({
    id,
    name: t.name,
    description: t.description,
    kind: t.kind,
    minVersion: "v1.0.0",
    files: Object.entries(t.files).map(([path, content]) => ({ path, size: Buffer.byteLength(content), sha256: sha(path === t.damaged ? content + "#" : content) })),
  })),
});

const catalog = createServer((req, res) => {
  const path = decodeURIComponent(new URL(req.url ?? "/", "http://x").pathname);
  if (path === "/index.json") return res.end(index);
  const [, id, ...rest] = path.split("/");
  const content = templates[id]?.files[rest.join("/")];
  if (content === undefined) {
    res.statusCode = 404;
    return res.end();
  }
  res.end(content);
});

catalog.listen(0, "127.0.0.1", () => {
  const address = catalog.address();
  // Without a catalog: a port that was free a moment ago, where nothing answers.
  const url = `http://127.0.0.1:${address.port}/`;
  if (noCatalog) catalog.close();
  start(url);
});

function start(url) {
  const dir = mkdtempSync(join(tmpdir(), "runnel-e2e-"));
  if (empty) {
    writeFileSync(join(dir, "project.yaml"), "kind: Project\napiVersion: runnel/v1\nname: demo\n");
    mkdirSync(join(dir, "environments"));
    for (const env of ["dev", "prod"]) writeFileSync(join(dir, "environments", `${env}.environment.yaml`), "kind: Environment\napiVersion: runnel/v1\n");
  } else cpSync(join(repo, "examples", "hello"), dir, { recursive: true });
  const config = mkdtempSync(join(tmpdir(), "runnel-e2e-config-"));
  const env = { ...process.env, XDG_CONFIG_HOME: config, APPDATA: config, LOCALAPPDATA: config, RUNNEL_MASTER_KEY: randomBytes(32).toString("base64") };
  const binary = join(repo, "bin", process.platform === "win32" ? "runnel.exe" : "runnel");
  // The cache of the catalog goes beside the run history, in a folder of the copy that the explorer hides.
  const server = spawn(binary, ["serve", dir, "--port", port, "--history-dir", join(dir, ".history"), "--templates-url", url, "--no-triggers"], { stdio: "inherit", env });
  const stop = () => server.kill("SIGINT");
  process.on("SIGINT", stop);
  process.on("SIGTERM", stop);
  server.on("exit", (code) => {
    catalog.close();
    rmSync(dir, { recursive: true, force: true });
    rmSync(config, { recursive: true, force: true });
    process.exit(code ?? 0);
  });
}
