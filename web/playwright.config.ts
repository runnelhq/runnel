import { defineConfig, devices } from "@playwright/test";

// End-to-end tests of the editor against a real "runnel serve" with examples/hello.
// The binary must have been built with the editor: "make e2e" does both.
const port = 7399;
/** Port of the server on a temporary copy of the example project (see e2e/serve-copy.mjs). */
const editPort = 7398;
/** Port of the server on examples/pipelines (documents, E17). */
const docsPort = 7397;
/** Port of the server in an empty folder without project (start page, R10; see e2e/serve-empty.mjs). */
const emptyPort = 7396;
/** Port of the server on a copy of the example project with a key for the local secret store (S39g2). */
const secretsPort = 7395;
/** Port of the server on a copy of the example project for the data of each step (E23b), with a key for the local secret store. */
const dataPort = 7394;
/** Port of the server on a copy of the example project for the results of the links (E23d2). */
const linksPort = 7393;
/** Port of the server on a copy of the example project for trying expressions (E25b), with a key for the local secret store. */
const tryPort = 7392;
/** Port of the server on a copy of the example project for the join modes (E26), whose project.yaml the test changes. */
const joinPort = 7391;
/** Port of the server on examples/hello with triggers off (runnel serve --no-triggers, E37); only read. */
const offPort = 7390;
/** Ports of the servers on copies of examples/sub-workflows and examples/pipelines (log of the examples in the editor). */
const subWorkflowsPort = 7389;
const pipelinesPort = 7388;
/** Port of the server on a copy of examples/tests (test files in the editor, E46b). */
const testsPort = 7387;
/** Ports of the servers with a template catalog of their own and without a reachable one (E32c1, e2e/serve-templates.mjs). */
const templatesPort = 7386;
const noCatalogPort = 7385;
/** Port of the server on an empty project with a template catalog of its own (E32c2). */
const emptyTemplatesPort = 7384;

/**
 * The browser of the run: chromium by default; the CI runs firefox (Linux) and msedge
 * (Windows) on main and once a week, one browser per job with servers of its own.
 */
const browsers = {
  chromium: devices["Desktop Chrome"],
  firefox: devices["Desktop Firefox"],
  msedge: { ...devices["Desktop Edge"], channel: "msedge" },
};
/**
 * The tests read and write the clipboard. Chromium and Edge need the permissions for it;
 * Firefox knows no such permissions and allows reading through its settings instead.
 */
const clipboard = {
  chromium: { permissions: ["clipboard-read", "clipboard-write"] },
  firefox: { launchOptions: { firefoxUserPrefs: { "dom.events.asyncClipboard.readText": true, "dom.events.testing.asyncClipboard": true } } },
  msedge: { permissions: ["clipboard-read", "clipboard-write"] },
};
const browser = (process.env.E2E_BROWSER ?? "chromium") as keyof typeof browsers;
if (!(browser in browsers)) {
  throw new Error(`E2E_BROWSER: unknown browser "${browser}" (chromium, firefox or msedge)`);
}

/** Stop the servers with SIGTERM, so that the scripts in e2e/ remove their temporary folders. */
const gracefulShutdown = { signal: "SIGTERM" as const, timeout: 5_000 };

export default defineConfig({
  testDir: "./e2e",
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: 0,
  reporter: process.env.CI ? [["list"], ["html", { open: "never" }]] : "list",
  use: {
    baseURL: `http://127.0.0.1:${port}`,
    // Firefox and Edge run only on main and once a week, where failures are rare and hard to
    // repeat: the HTML report keeps the trace of each failed test (network, DOM, console).
    // In Chromium of each PR the recording would cost too much time.
    trace: browser === "chromium" ? "off" : "retain-on-failure",
  },
  // A desktop screen (the editor targets desktop PCs, decision for mockup E4); with the
  // properties panel (E7), 1280 × 720 leaves the canvas too narrow for the examples at 100 %.
  projects: [{ name: browser, use: { ...browsers[browser], ...clipboard[browser], viewport: { width: 1440, height: 900 } } }],
  webServer: [
    {
      // e2e/serve.mjs keeps the run history in a temporary folder (ADR 0026).
      command: `node e2e/serve.mjs ../examples/hello --port ${port}`,
      url: `http://127.0.0.1:${port}/api/v1/version`,
      reuseExistingServer: false,
      timeout: 30_000,
      gracefulShutdown,
    },
    {
      // examples/pipelines with its README.md, which opens at the start (e2e/markdown.spec.ts);
      // only read, and on a server of its own so that other tests start without it.
      command: `node e2e/serve.mjs ../examples/pipelines --port ${docsPort} --triggers=`,
      url: `http://127.0.0.1:${docsPort}/api/v1/version`,
      reuseExistingServer: false,
      timeout: 30_000,
      gracefulShutdown,
    },
    {
      // A copy of the example project for tests that save files (e2e/edit.spec.ts).
      command: `node e2e/serve-copy.mjs ${editPort}`,
      url: `http://127.0.0.1:${editPort}/api/v1/version`,
      reuseExistingServer: false,
      timeout: 30_000,
      gracefulShutdown,
    },
    {
      // An empty folder without project: the start page creates one (e2e/start.spec.ts).
      command: `node e2e/serve-empty.mjs ${emptyPort}`,
      url: `http://127.0.0.1:${emptyPort}/api/v1/version`,
      reuseExistingServer: false,
      timeout: 30_000,
      gracefulShutdown,
    },
    {
      // Setting and deleting values of the local secret store (e2e/secrets.spec.ts): a store
      // of its own in the configuration folder of the test, with a random key.
      command: `node e2e/serve-copy.mjs ${secretsPort} --secret-key --triggers=`,
      url: `http://127.0.0.1:${secretsPort}/api/v1/version`,
      reuseExistingServer: false,
      timeout: 30_000,
      gracefulShutdown,
    },
    {
      // Runs whose step data the tab "Data" shows (e2e/data.spec.ts): a project of its own, so
      // that the last run started in the editor is that of the test, with a secret in the local store.
      command: `node e2e/serve-copy.mjs ${dataPort} --secret-key --triggers=`,
      url: `http://127.0.0.1:${dataPort}/api/v1/version`,
      reuseExistingServer: false,
      timeout: 30_000,
      gracefulShutdown,
    },
    {
      // Results of the links after a run (e2e/links.spec.ts): a project of its own, so that the
      // last run started in the editor is that of the test.
      command: `node e2e/serve-copy.mjs ${linksPort} --triggers=`,
      url: `http://127.0.0.1:${linksPort}/api/v1/version`,
      reuseExistingServer: false,
      timeout: 30_000,
      gracefulShutdown,
    },
    {
      // "Try it" in the expression editor (e2e/try.spec.ts): a project of its own, so that the last
      // run started in the editor is that of the test, with a secret in the local store.
      command: `node e2e/serve-copy.mjs ${tryPort} --secret-key --triggers=`,
      url: `http://127.0.0.1:${tryPort}/api/v1/version`,
      reuseExistingServer: false,
      timeout: 30_000,
      gracefulShutdown,
    },
    {
      // The join modes (e2e/join.spec.ts): a project of its own, whose settings.defaultJoin the
      // test changes, and whose last run started in the editor is that of the test.
      command: `node e2e/serve-copy.mjs ${joinPort} --triggers=`,
      url: `http://127.0.0.1:${joinPort}/api/v1/version`,
      reuseExistingServer: false,
      timeout: 30_000,
      gracefulShutdown,
    },
    {
      // Triggers off (e2e/triggers-off.spec.ts): the editor next to the Windows service.
      command: `node e2e/serve.mjs ../examples/hello --port ${offPort} --no-triggers`,
      url: `http://127.0.0.1:${offPort}/api/v1/version`,
      reuseExistingServer: false,
      timeout: 30_000,
      gracefulShutdown,
    },
    {
      // Copies of the examples whose runs write files (e2e/examples.spec.ts).
      command: `node e2e/serve-copy.mjs ${subWorkflowsPort} --example=sub-workflows --no-triggers`,
      url: `http://127.0.0.1:${subWorkflowsPort}/api/v1/version`,
      reuseExistingServer: false,
      timeout: 30_000,
      gracefulShutdown,
    },
    {
      command: `node e2e/serve-copy.mjs ${pipelinesPort} --example=pipelines --no-triggers`,
      url: `http://127.0.0.1:${pipelinesPort}/api/v1/version`,
      reuseExistingServer: false,
      timeout: 30_000,
      gracefulShutdown,
    },
    {
      // Test files (e2e/tests.spec.ts): a copy, because a test saves the file it runs.
      command: `node e2e/serve-copy.mjs ${testsPort} --example=tests --no-triggers`,
      url: `http://127.0.0.1:${testsPort}/api/v1/version`,
      reuseExistingServer: false,
      timeout: 30_000,
      gracefulShutdown,
    },
    {
      // Templates (e2e/templates.spec.ts): a catalog of its own on this computer and a copy of
      // the example project, because a test creates files.
      command: `node e2e/serve-templates.mjs ${templatesPort}`,
      url: `http://127.0.0.1:${templatesPort}/api/v1/version`,
      reuseExistingServer: false,
      timeout: 30_000,
      gracefulShutdown,
    },
    {
      command: `node e2e/serve-templates.mjs ${noCatalogPort} --no-catalog`,
      url: `http://127.0.0.1:${noCatalogPort}/api/v1/version`,
      reuseExistingServer: false,
      timeout: 30_000,
      gracefulShutdown,
    },
    {
      command: `node e2e/serve-templates.mjs ${emptyTemplatesPort} --empty`,
      url: `http://127.0.0.1:${emptyTemplatesPort}/api/v1/version`,
      reuseExistingServer: false,
      timeout: 30_000,
      gracefulShutdown,
    },
  ],
});
