import { expect, test, type Page } from "@playwright/test";

// Test files in the editor (E46b2, mockup E46a) on a copy of examples/tests: the view
// "Result" with Run test (F5), the records of a pipeline test, status, outputs and path of a
// workflow test, a test that cannot run, and the marks in the explorer.

test.use({ baseURL: "http://127.0.0.1:7387" });

async function open(page: Page, file: string) {
  await page.goto("/");
  const tree = page.getByRole("tree");
  const folder = tree.getByRole("treeitem", { name: "tests", exact: true });
  await expect(folder).toBeVisible();
  if ((await folder.getAttribute("aria-expanded")) !== "true") await folder.getByText("tests", { exact: true }).click();
  await tree.getByText(file, { exact: true }).click();
  await expect(page.getByRole("button", { name: "Result", exact: true })).toHaveAttribute("aria-pressed", "true");
}

test("runs a pipeline test and shows its records", async ({ page }) => {
  await open(page, "wrong-gross.test.yaml");
  await expect(page.getByTestId("kind")).toHaveText("Test");
  await expect(page.getByTestId("test-result")).toContainText("The test has not run in this session.");
  await page.getByTestId("test-result").getByRole("button", { name: "Run test" }).click();

  const result = page.getByTestId("test-result");
  await expect(result).toHaveAttribute("data-status", "failed");
  await expect(page.getByTestId("test-status")).toHaveText("✖ Failed");
  await expect(page.getByTestId("test-headline")).toHaveText("2 differences");
  await expect(result).toContainText("Shows the differences of a test that fails");
  await expect(result).toContainText("pipelines/orders.pipeline.yaml");
  await expect(result).toContainText("← 3 records in this file");
  await expect(result).toContainText("csv.output writes nothing in a test; its records are compared");

  const records = page.getByTestId("records-write");
  await expect(records).toContainText("1 expected · 2 actual · 1 differs · 1 not expected");
  const rows = records.locator("tbody tr");
  await expect(rows).toHaveCount(2);
  await expect(rows.nth(0)).toHaveAttribute("data-mark", "diff");
  await expect(rows.nth(0)).toContainText("gross: expected 180, got 178.5");
  await expect(rows.nth(1)).toHaveAttribute("data-mark", "extra");
  await expect(rows.nth(1)).toContainText("Dee");

  // The mark in the explorer and the summary in the status bar.
  await expect(page.getByRole("tree").getByTestId("test-mark")).toHaveText("✖");
  await expect(page.getByRole("contentinfo")).toContainText("Test · pipeline orders · ✖ failed");

  // The target opens from the summary.
  await result.getByRole("button", { name: "orders", exact: true }).click();
  await expect(page.getByTestId("node-write")).toBeVisible();
});

test("runs a workflow test with F5 and shows status, outputs and path", async ({ page }) => {
  await open(page, "open-orders-few.test.yaml");
  await page.getByTestId("test-result").click();
  await page.keyboard.press("F5");

  const result = page.getByTestId("test-result");
  await expect(result).toHaveAttribute("data-status", "failed");
  await expect(result).toContainText("Mocks");
  await expect(page.getByTestId("test-run-status")).toContainText("✔ succeeded");
  await expect(page.getByTestId("test-run-status")).toContainText("as expected");
  const outputs = page.getByTestId("test-outputs").locator("tbody tr");
  await expect(outputs).toHaveCount(1);
  await expect(outputs.first()).toHaveAttribute("data-mark", "diff");
  await expect(outputs.first()).toContainText("OPEN21");

  const path = page.getByTestId("test-path");
  await expect(path.getByTestId("path-fetch")).toHaveAttribute("data-status", "mock");
  await expect(path.getByTestId("path-many")).toHaveAttribute("data-status", "skipped");
  await expect(path.getByTestId("path-many")).toContainText("expected to run");
  await expect(path.getByTestId("path-few")).toHaveAttribute("data-status", "succeeded");
  await expect(result).toContainText("are shown, not compared");
  await expect(page.getByTestId("test-log")).toContainText("[few] 1 open orders");
});

test("shows why a test cannot run and where", async ({ page }) => {
  await open(page, "open-orders-many.test.yaml");
  await page.getByRole("button", { name: "YAML", exact: true }).click();
  const editor = page.locator(".cm-content");
  await editor.click();
  await page.keyboard.press("ControlOrMeta+A");
  await page.keyboard.insertText("kind: Test\napiVersion: runnel/v1\nworkflow: open-orders\nexpect:\n  ran: [nope]\n");
  await page.getByRole("button", { name: "Result", exact: true }).click();
  // Run test saves the changed file first.
  await page.getByRole("button", { name: "Run test F5" }).click();

  const error = page.getByTestId("test-error");
  await expect(page.getByTestId("test-status")).toHaveText("! Error");
  await expect(page.getByTestId("test-headline")).toHaveText("The test did not run");
  await expect(error).toContainText("nope");
  await expect(error).toContainText("tests/open-orders-many.test.yaml:5:");
  await expect(page.getByRole("tree").getByTestId("test-mark")).toHaveText("!");
  await error.getByRole("button", { name: "Show in YAML" }).click();
  await expect(page.getByRole("button", { name: "YAML", exact: true })).toHaveAttribute("aria-pressed", "true");
});
