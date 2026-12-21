import { readFileSync } from "node:fs";
import type { APIRequestContext, Page } from "@playwright/test";
import { expect, test } from "./copy";

// A pipeline executor on the canvas and in the panel (mockup design/mockups/s56b-mapping.html,
// states executor and exlink; S25c2): its pipeline as a chip, the output of each data link as a
// label, the outputs in the panel and on the link, chosen in the link menu. Against the server on
// a temporary copy of examples/hello with the executor of examples/pipelines.
test.describe.configure({ mode: "serial" });

const example = (name: string) => readFileSync(new URL(`../../examples/pipelines/pipelines/${name}`, import.meta.url), "utf8");
const files: Record<string, string> = {
  "pipelines/customer-letter.pipeline.yaml": example("customer-letter.pipeline.yaml"),
  "pipelines/customer-letters.pipeline.yaml": example("customer-letters.pipeline.yaml"),
};

const put = async (request: APIRequestContext, path: string, data: string) =>
  expect((await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data })).ok()).toBe(true);

test.beforeEach(async ({ request }) => {
  for (const [path, data] of Object.entries(files)) await put(request, path, data);
});

test.afterAll(async ({ request }) => {
  for (const path of Object.keys(files)) await request.delete(`/api/v1/files/${path}`, { headers: { "If-Match": "*" } });
});

const open = async (page: Page) => {
  await page.goto("/");
  await page.getByRole("treeitem", { name: "customer-letters.pipeline.yaml" }).click();
  await expect(page.getByTestId("node-letters")).toBeVisible();
};

/** The output labels of the links of letters: to sent, done and failed. */
const labels = (page: Page) => [page.getByTestId("output-1"), page.getByTestId("output-2"), page.getByTestId("output-3")];

test("an executor labels its links and shows its outputs in the panel", async ({ page }) => {
  await open(page);
  const node = page.getByTestId("node-letters");
  await expect(node.getByTestId("mapped")).toHaveText("customer-letter");
  const [sent, done, failed] = labels(page);
  await expect(sent).toHaveText("rows");
  await expect(done).toHaveText("main");
  await expect(failed).toHaveCount(0);

  await node.click();
  const panel = page.getByTestId("properties");
  await expect(panel.locator('[data-field="with.pipeline"] select')).toHaveValue("customer-letter");
  const outputs = panel.getByTestId("executor-outputs");
  await expect(outputs.getByLabel("Output rows")).toHaveValue("sent");
  await expect(outputs.getByRole("row").nth(1)).toContainText("done");
  await expect(outputs.getByRole("row").nth(2)).toContainText("failed");
  // rows is not a field of the configuration, the renames have sections of their own.
  await expect(panel.locator('[data-field="with.rows"]')).toHaveCount(1);
  await expect(panel.getByRole("button", { name: /Fields in/ })).toBeVisible();
  await expect(panel.getByRole("button", { name: /Outgoing fields/ })).toHaveCount(0);

  // Choosing done as rows in the panel moves the label.
  await outputs.getByLabel("Output rows").selectOption("done");
  await expect(sent).toHaveText("main");
  await expect(done).toHaveText("rows");
});

test("the link menu chooses the output of a link, and its panel shows it with its fields", async ({ page }) => {
  await open(page);
  const [sent, done, failed] = labels(page);
  // done becomes rows: sent is main again.
  await page.getByTestId("link-2").click();
  const menu = page.getByRole("menu", { name: "Link" });
  await expect(menu.getByRole("menuitemradio", { name: /main/ })).toHaveAttribute("aria-checked", "true");
  await expect(menu.getByRole("menuitemradio", { name: /^Data/ })).toHaveCount(0);
  await menu.getByRole("menuitemradio", { name: /rows/ }).click();
  await expect(done).toHaveText("rows");
  await expect(sent).toHaveText("main");

  // W on the error link makes it a data link with the output rows.
  await page.getByTestId("link-3").click();
  await page.keyboard.press("w");
  await expect(failed).toHaveText("rows");
  await expect(done).toHaveText("main");

  // The panel of a link to rows: its output and the fields from core.to-result of the pipeline.
  const panel = page.getByTestId("link-properties");
  await page.getByTestId("link-3").click();
  await page.keyboard.press("Escape");
  const output = panel.getByRole("group", { name: "Output" });
  await expect(output.getByRole("button", { name: "rows" })).toHaveAttribute("aria-pressed", "true");
  await expect(panel.getByTestId("fields")).toContainText("file");
  await output.getByRole("button", { name: "main" }).click();
  await expect(failed).toHaveText("main");
  await expect(panel.getByTestId("fields")).not.toContainText("file");
});
