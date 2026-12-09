import { readFileSync } from "node:fs";
import { expect, test, type Page } from "@playwright/test";

// The examples run in the editor with the log of the called workflows and pipelines
// (manual tests W30, W33, W42 and W45 of docs/TESTPLAN.md), each on a copy of its example
// (e2e/serve-copy.mjs), since the runs write files.

/**
 * Opens a workflow, runs it with the defaults of its parameters and waits for the end. All
 * workflows here have parameters and run once on their copy, so the editor always asks for
 * the values first. Run is clicked only once the workflow is shown on the canvas: a click
 * while it was still loading started nothing (Edge on Windows).
 */
async function run(page: Page, file: string, status = "✔ Succeeded") {
  await page.goto("/");
  await page.getByRole("tree").getByText(file, { exact: true }).click();
  await expect(page.getByTestId("node-start")).toBeVisible();
  await page.getByRole("button", { name: "Run", exact: true }).click();
  await page.getByRole("dialog", { name: `Run ${file}` }).getByRole("button", { name: "Run" }).click();
  await expect(page.getByTestId("log-status")).toContainText(status, { timeout: 20_000 });
  return page.getByRole("log", { name: "Run log" });
}

test.describe("sub-workflows", () => {
  test.use({ baseURL: "http://127.0.0.1:7389" });

  // W30: the lines of the called workflow appear with the action that called it.
  test("shows the log of the called workflows", async ({ page }) => {
    const log = await run(page, "nightly.workflow.yaml");
    await expect(log).toContainText("import-region/check: Importing 12 orders of region north");
    await expect(log).toContainText("import-region/check: Importing 25 orders of region south");
    await expect(log).toContainText("north: 12 orders, south: 25 orders");
  });
});

test.describe("pipelines", () => {
  test.use({ baseURL: "http://127.0.0.1:7388" });

  // W42: the log of the pipeline that the workflow starts, and the outputs.
  test("shows the log of a pipeline started by a workflow", async ({ page }) => {
    const log = await run(page, "import.workflow.yaml");
    await expect(log).toContainText("customers/write: wrote 2 rows to out/customers-crm.csv");
    await expect(log).toContainText("Batch 7: 2 customer(s) exported");
    await expect(log).toContainText("1 customer(s) rejected, see customers-rejected.csv");
  });

  // W45: a pipeline per file (forEach), each line with its entry.
  test("shows the log of each entry of forEach", async ({ page }) => {
    const log = await run(page, "each-file.workflow.yaml");
    await expect(log).toContainText("[1/2] total/read: read 2 rows from");
    await expect(log).toContainText("[2/2] total/sum: 3 records in 1 groups");
    await expect(log).toContainText("orders-2026-11-18.csv: 2 orders, 350.5; orders-2026-11-19.csv: 3 orders, 1145.25");
  });
});

test.describe("disabled link", () => {
  test.use({ baseURL: "http://127.0.0.1:7398" });
  const path = "workflows/examples-disabled.workflow.yaml";
  const original = readFileSync(new URL("../../examples/hello/workflows/hello.workflow.yaml", import.meta.url), "utf8");

  test.afterAll(async ({ request }) => {
    await request.delete(`/api/v1/files/${path}`, { headers: { "If-Match": "*" } });
  });

  // W33: with the link to the end action disabled, the run succeeds with a warning
  // without action.
  test("warns when the end action was not reached", async ({ page }) => {
    const disabled = original.replace(/\{ from: pause, to: done \}/, "{ from: pause, to: done, disabled: true }");
    expect(disabled).not.toBe(original);
    expect((await page.request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data: disabled })).ok()).toBe(true);
    const log = await run(page, "examples-disabled.workflow.yaml");
    const warning = log.locator('[data-level="warn"]').filter({ hasText: 'workflow ended without reaching its end action "done" (no link led there)' });
    await expect(warning).toHaveCount(1);
  });
});
