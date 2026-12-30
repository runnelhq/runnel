import { expect, test, type Page } from "@playwright/test";

// Test files in the editor (E46b2, E46b3, mockup E46a) on a copy of examples/tests: the view
// "Result" with Run test (F5), the records of a pipeline test, status, outputs and path of a
// workflow test, a test that cannot run, the marks in the explorer, "Accept actual…", the tab
// "Tests" below a pipeline and "Run tests in folder".

test.use({ baseURL: "http://127.0.0.1:7387" });
// One after the other: tests change files of the copy, and the server runs two tests at a time.
test.describe.configure({ mode: "default" });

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
  await expect(page.getByTestId("crumbs")).toHaveAttribute("data-kind", "Test");
  await expect(page.getByTestId("test-result")).toContainText("The test has not run in this session");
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
  // Light text on red, and the tooltip of the editor on the sign.
  await expect(path.getByText("expected to run")).toHaveCSS("color", "rgb(255, 255, 255)");
  await expect(path.getByTestId("path-many").getByRole("img", { name: "skipped" })).toHaveAttribute("data-tip", "skipped");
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
  // Run saves the changed file first (mockup E48: like Run of a workflow, without the arrow).
  const run = page.getByRole("button", { name: "Run", exact: true });
  await expect(run).toHaveAttribute("data-tip", "Run: saves the file and runs the test");
  await run.click();

  const error = page.getByTestId("test-error");
  await expect(page.getByTestId("test-status")).toHaveText("! Error");
  await expect(page.getByTestId("test-headline")).toHaveText("The test did not run");
  await expect(error).toContainText("nope");
  await expect(error).toContainText("tests/open-orders-many.test.yaml:5:");
  await expect(page.getByRole("tree").getByTestId("test-mark")).toHaveText("!");
  await error.getByRole("button", { name: "Show in YAML" }).click();
  await expect(page.getByRole("button", { name: "YAML", exact: true })).toHaveAttribute("aria-pressed", "true");
});

/** Replaces the text of the open file in the view YAML and goes back to Result. */
async function replaceText(page: Page, text: string) {
  await page.getByRole("button", { name: "YAML", exact: true }).click();
  await page.locator(".cm-content").click();
  await page.keyboard.press("ControlOrMeta+A");
  await page.keyboard.insertText(text);
  await page.getByRole("button", { name: "Result", exact: true }).click();
}

test("accepts the actual records after showing the change", async ({ page }) => {
  await open(page, "read-file.test.yaml");
  await replaceText(
    page,
    "kind: Test\napiVersion: runnel/v1\npipeline: orders\ninputs:\n  read:\n    records:\n      - { nr: 2, customer: Bob, amount: 150 }\n" +
      "expect:\n  write:\n    records:\n      - { nr: 2, customer: Bob, amount: 150, gross: 1 }\n",
  );
  const accept = page.getByRole("button", { name: "Accept actual…" });
  await page.getByRole("button", { name: "Run", exact: true }).click();
  await expect(page.getByTestId("test-headline")).toHaveText("1 difference");
  await expect(accept).toBeEnabled();
  await accept.click();

  const dialog = page.getByRole("dialog", { name: "Accept actual records" });
  await expect(dialog).toContainText("The records that reached write become the expected ones");
  await expect(dialog).toContainText("records under expect.write");
  const preview = dialog.getByTestId("accept-preview");
  await expect(preview.locator('[data-kind="del"]')).toContainText("gross: 1");
  await expect(preview.locator('[data-kind="add"]')).toContainText("178.5");
  await expect(dialog).toContainText("Changes 1 file.");
  await expect(dialog.getByRole("checkbox", { name: /Run the test again afterwards/ })).toBeChecked();
  await dialog.getByRole("button", { name: "Accept" }).click();

  // The file is written, the tab shows it, and the test runs again and passes.
  await expect(dialog).toBeHidden();
  await expect(page.getByTestId("test-status")).toHaveText("✔ Passed");
  await expect(accept).toBeDisabled();
  await page.getByRole("button", { name: "YAML", exact: true }).click();
  await expect(page.locator(".cm-content")).toContainText("178.5");
});

test("lists the tests of a pipeline, runs them and creates a new one", async ({ page }) => {
  await page.goto("/");
  const tree = page.getByRole("tree");
  const folder = tree.getByRole("treeitem", { name: "pipelines", exact: true });
  if ((await folder.getAttribute("aria-expanded")) !== "true") await folder.getByText("pipelines", { exact: true }).click();
  await tree.getByText("orders.pipeline.yaml", { exact: true }).click();
  await page.getByRole("button", { name: "Tests", exact: true }).click();

  const panel = page.getByTestId("tests-panel");
  await expect(panel.getByRole("button", { name: "This pipeline · 3" })).toHaveAttribute("aria-pressed", "true");
  await expect(panel.getByTestId("test-row")).toHaveCount(3);
  await panel.getByRole("button", { name: "Run all" }).click();
  await expect(panel.getByTestId("tests-summary")).toContainText("1 failed");
  const wrong = panel.getByTestId("test-row").filter({ hasText: "wrong-gross.test.yaml" });
  await expect(wrong).toContainText("✖ Failed");
  await expect(wrong).toContainText("pipeline orders");
  await expect(wrong).toContainText("write row 1 field gross: expected 180, got 178.5 · +1 more");
  await expect(panel.getByTestId("test-row").filter({ hasText: "large-orders.test.yaml" })).toContainText("✔ Passed");
  await expect(page.getByTestId("tests-failed")).toHaveText("✖ 1");

  // All tests of the project, with those of the workflow not run yet.
  await panel.getByRole("button", { name: /^All · / }).click();
  await expect(panel.getByTestId("test-row").filter({ hasText: "open-orders-few.test.yaml" })).toContainText("workflow open-orders");

  // A new test of the pipeline opens in its own tab.
  await panel.getByRole("button", { name: "New test…" }).click();
  const dialog = page.getByRole("dialog", { name: "New test" });
  await expect(dialog.getByRole("textbox", { name: "Name of the new test" })).toHaveValue("orders");
  await dialog.getByRole("button", { name: "Create" }).click();
  await expect(page.getByTestId("crumbs")).toHaveAttribute("data-kind", "Test");
  await expect(page.getByRole("tab", { name: /orders\.test\.yaml/ })).toBeVisible();
});

test("runs the tests of a folder from the explorer", async ({ page }) => {
  await page.goto("/");
  const tree = page.getByRole("tree");
  const folder = tree.getByRole("treeitem", { name: "tests", exact: true });
  await expect(folder).toBeVisible();
  if ((await folder.getAttribute("aria-expanded")) !== "true") await folder.getByText("tests", { exact: true }).click();
  await folder.getByText("tests", { exact: true }).click({ button: "right" });
  await page.getByRole("menuitem", { name: /Run tests in folder/ }).click();
  const mark = (file: string) => tree.getByRole("treeitem", { name: file }).getByTestId("test-mark");
  await expect(mark("wrong-gross.test.yaml")).toHaveText("✖");
  await expect(mark("large-orders.test.yaml")).toHaveText("✔");
});
