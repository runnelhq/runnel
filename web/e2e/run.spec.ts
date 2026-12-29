import { readFileSync } from "node:fs";
import type { Page } from "@playwright/test";
import { expect, test } from "./copy";

// Running in the editor (mockup design/mockups/e8-run.html), against the server on a temporary
// copy of examples/hello (e2e/copy.ts, one per worker), on its own copy of parallel.workflow.yaml.
test.describe.configure({ mode: "serial" });

const path = "workflows/run.workflow.yaml";
const original = readFileSync(new URL("../../examples/hello/workflows/parallel.workflow.yaml", import.meta.url), "utf8");

test.beforeEach(async ({ request }) => {
  await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data: original });
});

async function open(page: Page) {
  await page.goto("/");
  await page.getByRole("tree").getByText("run.workflow.yaml", { exact: true }).click();
  await expect(page.getByTestId("node-fetch-b")).toBeVisible();
}

const node = (page: Page, id: string) => page.getByTestId(`node-${id}`);
const runButton = (page: Page) => page.getByRole("button", { name: "Run", exact: true });

/** Starts a run via the dialog with the given parameters. */
async function runWith(page: Page, params: Record<string, string>) {
  const dialog = page.getByRole("dialog", { name: "Run run.workflow.yaml" });
  await expect(dialog).toBeVisible();
  for (const [name, value] of Object.entries(params)) await dialog.getByLabel(name).fill(value);
  await dialog.getByRole("button", { name: "Run" }).click();
  await expect(dialog).toHaveCount(0);
}

test("runs a workflow and shows the status of each action", async ({ page }) => {
  await open(page);
  // The first run of a workflow with parameters asks for the values.
  await runButton(page).click();
  const dialog = page.getByRole("dialog", { name: "Run run.workflow.yaml" });
  await expect(dialog.getByLabel("Environment")).toHaveText("dev (default)");
  await expect(dialog.getByLabel("DELAY_A")).toHaveAttribute("placeholder", "2s (default)");
  await runWith(page, { DELAY_B: "oops" });

  // While running: Cancel instead of Run, fetch-a runs, fetch-b failed at once.
  await expect(page.getByRole("button", { name: "Cancel" })).toBeVisible();
  await expect(page.getByTestId("run-status")).toContainText("Running (dev)");
  await expect(node(page, "fetch-a")).toHaveAttribute("data-run", "running");
  await expect(node(page, "fetch-b")).toHaveAttribute("data-run", "failed");
  await expect(node(page, "report-error")).toHaveAttribute("data-run", "succeeded");

  // Finished: the failure was handled by the failure link, so the run succeeded.
  await expect(page.getByTestId("run-status")).toContainText("✔ Last run succeeded", { timeout: 10_000 });
  await expect(node(page, "combine")).toHaveAttribute("data-run", "succeeded");
  await expect(node(page, "fetch-a").getByTestId("duration")).toHaveText(/^2\.\d s$/);
  await expect(runButton(page)).toBeVisible();
  // fetch-b → combine (success) was not followed.
  await expect(page.getByTestId("link-3")).toHaveAttribute("data-result", "not followed");

  // Moving keeps the status; changing the actions hides it (decision for mockup E8).
  const box = (await node(page, "start").boundingBox())!;
  await page.mouse.move(box.x + 60, box.y + 20);
  await page.mouse.down();
  await page.mouse.move(box.x + 60, box.y + 60, { steps: 5 });
  await page.mouse.up();
  await expect(page.getByTestId("unsaved")).toBeVisible();
  await expect(node(page, "start")).toHaveAttribute("data-run", "succeeded");
  await node(page, "report-error").click();
  await page.keyboard.press("Delete");
  await expect(node(page, "report-error")).toHaveCount(0);
  await expect(node(page, "start")).not.toHaveAttribute("data-run");
});

/** The newest run of the test workflow on the server (the list is newest first). */
async function newestRun(page: Page): Promise<{ id: string; status: string } | undefined> {
  const { runs } = (await (await page.request.get("/api/v1/runs")).json()) as { runs: { id: string; path: string; status: string }[] };
  return runs.find((r) => r.path === path);
}

/** Waits until a run newer than previous (an id) has finished on the server. */
async function waitForRunAfter(page: Page, previous: string | undefined) {
  const finished = async () => {
    const run = await newestRun(page);
    return run !== undefined && run.id !== previous && run.status !== "running";
  };
  await expect.poll(finished, { timeout: 10_000 }).toBe(true);
}

test("Run uses the remembered values; the arrow changes them", async ({ page }) => {
  await open(page);
  let previous = (await newestRun(page))?.id;
  await runButton(page).click();
  await runWith(page, { DELAY_A: "0s", DELAY_B: "oops" });
  await waitForRunAfter(page, previous);
  previous = (await newestRun(page))?.id;
  await expect(page.getByTestId("run-status")).toContainText("Last run succeeded", { timeout: 10_000 });

  // F5 runs again without the dialog, with the same values. The canvas shows the same
  // as after the first run, so the test waits for the run on the server: a run started
  // while another one is running is ignored.
  await page.keyboard.press("F5");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await waitForRunAfter(page, previous);
  previous = (await newestRun(page))?.id;
  await expect(node(page, "fetch-b")).toHaveAttribute("data-run", "failed");
  await expect(page.getByTestId("run-status")).toContainText("Last run succeeded", { timeout: 10_000 });

  await page.getByRole("button", { name: "Run with other values" }).click();
  const dialog = page.getByRole("dialog", { name: "Run run.workflow.yaml" });
  await expect(dialog.getByLabel("DELAY_B")).toHaveValue("oops");
  await runWith(page, { DELAY_B: "" });
  await waitForRunAfter(page, previous);
  await expect(page.getByTestId("run-status")).toContainText("Last run succeeded", { timeout: 10_000 });
  await expect(node(page, "fetch-b")).toHaveAttribute("data-run", "succeeded");
  await expect(node(page, "report-error")).toHaveAttribute("data-run", "skipped");
});

test("cancels a run", async ({ page }) => {
  await open(page);
  await runButton(page).click();
  await runWith(page, { DELAY_A: "30s" });
  await expect(node(page, "fetch-a")).toHaveAttribute("data-run", "running");
  await page.getByRole("button", { name: "Cancel" }).click();
  await expect(page.getByTestId("run-status")).toContainText("■ Last run cancelled");
  await expect(node(page, "fetch-a")).toHaveAttribute("data-run", "cancelled");
  await expect(node(page, "combine")).toHaveAttribute("data-run", "skipped");
});

test("asks before running with unsaved changes and reports runs that cannot start", async ({ page, request }) => {
  await open(page);
  const box = (await node(page, "combine").boundingBox())!;
  await page.mouse.move(box.x + 60, box.y + 20);
  await page.mouse.down();
  await page.mouse.move(box.x + 60, box.y + 60, { steps: 5 });
  await page.mouse.up();
  await expect(page.getByTestId("unsaved")).toBeVisible();

  await runButton(page).click();
  const ask = page.getByRole("alertdialog", { name: "Save before running?" });
  await ask.getByRole("button", { name: "Cancel" }).click();
  await expect(page.getByTestId("unsaved")).toBeVisible();
  await runButton(page).click();
  await ask.getByRole("button", { name: "Save and run" }).click();
  await expect(page.getByTestId("unsaved")).toHaveCount(0);
  const saved = await (await request.get(`/api/v1/files/${path}`)).text();
  expect(saved).not.toEqual(original);
  await runWith(page, {});
  await expect(page.getByTestId("run-status")).toContainText("Last run succeeded", { timeout: 10_000 });

  // A workflow with errors does not start.
  await request.put(`/api/v1/files/${path}`, {
    headers: { "If-Match": "*" },
    data: original.replace("message: Both branches are done", "level: loud"),
  });
  await open(page);
  await page.keyboard.press("F5");
  await expect(page.getByRole("alert").filter({ hasText: "Could not start the run" })).toBeVisible();
  await expect(page.getByRole("region", { name: "Problems and log" }).getByRole("table")).toBeVisible();
});

test("shows the log of the run, waiting actions and the result in the panel", async ({ page }) => {
  await open(page);
  await runButton(page).click();
  await runWith(page, { DELAY_A: "2s", DELAY_B: "0s" });

  // The log opens with the run; combine waits for fetch-a (join: all).
  const log = page.getByRole("log", { name: "Run log" });
  await expect(log).toBeVisible();
  await expect(page.getByTestId("log-status")).toContainText("Running");
  await expect(node(page, "combine")).toHaveAttribute("data-run", "waiting");
  await expect(log).toContainText("waiting for 1 more incoming link (join: all)");
  await expect(page.getByTestId("log-status")).toContainText("✔ Succeeded", { timeout: 10_000 });
  await expect(log).toContainText('workflow "run" started (environment dev)');
  await expect(log).toContainText("Both branches are done");
  await expect(log).toContainText('workflow "run" succeeded in 2.');

  // Debug lines can be hidden; the choice is remembered.
  await expect(log.locator('[data-level="debug"]').first()).toBeVisible();
  await page.getByRole("checkbox", { name: "Debug" }).uncheck();
  await expect(log.locator('[data-level="debug"]')).toHaveCount(0);
  await page.reload();
  await page.getByRole("tree").getByText("run.workflow.yaml", { exact: true }).click();
  await page.getByRole("region", { name: "Problems and log" }).getByRole("button", { name: "Log" }).click();
  await expect(page.getByText("No run yet.")).toBeVisible();

  // A failed action: its result in the panel, with a jump to the log line.
  await page.getByRole("button", { name: "Run with other values" }).click();
  await runWith(page, { DELAY_A: "0s", DELAY_B: "oops" });
  await expect(page.getByTestId("log-status")).toContainText("✔ Succeeded", { timeout: 10_000 });
  await expect(page.getByRole("checkbox", { name: "Debug" })).not.toBeChecked();
  const failed = log.locator('[data-level="error"]').filter({ hasText: "fetch-b" });
  await expect(failed).toContainText('failed after 0 s: invalid duration "oops"');

  await failed.getByRole("button", { name: "fetch-b" }).click(); // the action chip selects the action
  const result = page.getByTestId("last-run");
  await expect(result).toContainText("✖ Failed in the last run");
  await expect(result).toContainText('invalid duration "oops"');
  await log.evaluate((el) => (el.scrollTop = 0));
  await result.getByRole("button", { name: "Show in log" }).click();
  await expect(failed).toHaveClass(/outline-ring/);
  await expect(failed).toBeInViewport();

  await node(page, "combine").click();
  await expect(page.getByTestId("last-run")).toContainText("✔ Succeeded in the last run");
});

// Fix: an environment created after the editor was opened did not appear in the run dialog
// ("The project has no environments."), because the project was only loaded at the start.
test("offers an environment created after opening the editor", async ({ page, request }) => {
  await request.delete("/api/v1/files/environments/e2e-new.environment.yaml");
  await open(page);
  await page.getByRole("button", { name: "Run with other values" }).click();
  const dialog = page.getByRole("dialog", { name: "Run run.workflow.yaml" });
  await dialog.getByLabel("Environment").click();
  await expect(dialog.getByRole("option", { name: "dev (default) environments/" })).toHaveAttribute("aria-selected", "true");
  await expect(dialog.getByRole("option", { name: "e2e-new" })).toHaveCount(0);
  await page.keyboard.press("Escape");
  await dialog.getByRole("button", { name: "Cancel" }).click();

  await page.getByRole("button", { name: "New", exact: true }).click();
  await page.getByRole("menu", { name: "New" }).getByRole("menuitem", { name: /^Environment/ }).click();
  const input = page.getByRole("tree").getByRole("textbox", { name: "Name of the new environment" });
  await input.fill("e2e-new");
  await input.press("Enter");
  await expect(page.getByRole("tab", { name: /e2e-new\.environment\.yaml/ })).toHaveAttribute("aria-selected", "true");
  // <name>.environment.yaml without the field name (ADR 0032).
  expect(await (await request.get("/api/v1/files/environments/e2e-new.environment.yaml")).text()).toBe("kind: Environment\napiVersion: runnel/v1\nvariables: {}\n");

  await page.getByRole("tab", { name: /run\.workflow\.yaml/ }).click();
  await page.getByRole("button", { name: "Run with other values" }).click();
  await dialog.getByLabel("Environment").click();
  await expect(dialog.getByRole("option", { name: "e2e-new environments/" })).toHaveCount(1);
  await page.keyboard.press("Escape");
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await request.delete("/api/v1/files/environments/e2e-new.environment.yaml");
});

// Mockup E39: Run has nothing to start until the server has checked the file; a click (or F5)
// did nothing, silently. Now the button is disabled and names the reason.
test("Run waits until the workflow has loaded", async ({ page }) => {
  let release!: () => void;
  const held = new Promise<void>((resolve) => (release = resolve));
  await page.route("**/api/v1/validate", async (route) => {
    await held;
    await route.continue();
  });
  await page.goto("/");
  await page.getByRole("tree").getByText("run.workflow.yaml", { exact: true }).click();
  await expect(runButton(page)).toHaveAttribute("aria-disabled", "true");
  await expect(runButton(page)).toHaveAttribute("data-tip", "Run: available once the workflow has loaded");
  await expect(page.getByRole("button", { name: "Run with other values" })).toHaveAttribute("aria-disabled", "true");
  await expect(page.getByTestId("checking")).toBeVisible();
  // A click and F5 start nothing and open no dialog.
  await runButton(page).click({ force: true });
  await page.keyboard.press("F5");
  await expect(page.getByRole("dialog")).toHaveCount(0);

  release();
  await expect(node(page, "fetch-b")).toBeVisible();
  await expect(runButton(page)).not.toHaveAttribute("aria-disabled");
  await expect(runButton(page)).toHaveAttribute("data-tip", "Run");
  await expect(page.getByTestId("checking")).toHaveCount(0);
  // Once loaded, the click starts: the workflow has parameters, so the dialog asks for them.
  await runButton(page).click();
  await expect(page.getByRole("dialog", { name: "Run run.workflow.yaml" })).toBeVisible();
});

test("Run is disabled while the workflow has errors", async ({ page, request }) => {
  await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data: original.replace("actions:", "actions: [") });
  await page.goto("/");
  await page.getByRole("tree").getByText("run.workflow.yaml", { exact: true }).click();
  await expect(page.getByText("This workflow cannot be shown as a graph")).toBeVisible();
  await expect(runButton(page)).toHaveAttribute("aria-disabled", "true");
  await expect(runButton(page)).toHaveAttribute("data-tip", /^Run: fix the errors in this workflow first\n\d+ errors? · line \d+$/);
  await page.keyboard.press("F5");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.getByTestId("run-status")).toHaveCount(0);

  // The same in the YAML view.
  await page.getByRole("button", { name: "YAML", exact: true }).click();
  await expect(runButton(page)).toHaveAttribute("aria-disabled", "true");
  await page.getByRole("button", { name: "Canvas", exact: true }).click();
  await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data: original });
});
