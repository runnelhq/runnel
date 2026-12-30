import { readFileSync } from "node:fs";
import type { APIRequestContext, Page } from "@playwright/test";
import { expect, test } from "./copy";
import { choose, expectChosen } from "./editor";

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

/** The output labels of the links of letters: to sent, done, failed and runs. */
const labels = (page: Page) => [page.getByTestId("output-1"), page.getByTestId("output-2"), page.getByTestId("output-3"), page.getByTestId("output-4")];

test("an executor labels its links and shows its outputs in the panel", async ({ page }) => {
  await open(page);
  const node = page.getByTestId("node-letters");
  await expect(node.getByTestId("mapped")).toHaveText("customer-letter");
  const [sent, done, failed, runs] = labels(page);
  await expect(sent).toHaveText("rows");
  await expect(done).toHaveText("main");
  await expect(failed).toHaveCount(0);
  await expect(runs).toHaveText("results");

  await node.click();
  const panel = page.getByTestId("properties");
  await expectChosen(panel.locator('[data-field="with.pipeline"]').getByRole("combobox"), "customer-letter");
  const outputs = panel.getByTestId("executor-outputs");
  await expectChosen(outputs.getByLabel("Output results"), "runs");
  await expectChosen(outputs.getByLabel("Output rows"), "sent");
  await expect(outputs.getByRole("row").nth(2)).toContainText("done");
  await expect(outputs.getByRole("row").nth(3)).toContainText("failed");
  // rows and results are not fields of the configuration, the renames have sections of their own.
  await expect(panel.locator('[data-field="with.rows"]')).toHaveCount(1);
  await expect(panel.locator('[data-field="with.results"]')).toHaveCount(1);
  await expect(panel.getByRole("button", { name: /Fields in/ })).toBeVisible();
  await expect(panel.getByRole("button", { name: /Outgoing fields/ })).toHaveCount(0);

  // Choosing done as rows in the panel moves the label.
  await choose(outputs.getByLabel("Output rows"), "done");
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

test("the group of an executor is a switch with the field of its kind, and the link menu chooses results", async ({ page }) => {
  await open(page);
  await page.getByTestId("node-letters").click();
  const panel = page.getByTestId("properties");
  const group = panel.getByRole("group", { name: "Group" });
  await expect(group.getByRole("button", { name: "Each record" })).toHaveAttribute("aria-pressed", "true");
  await expect(panel.locator('[data-field="with.groupField"]')).toHaveCount(0);
  await group.getByRole("button", { name: "By field" }).click();
  await expect(group.getByRole("button", { name: "By field" })).toHaveAttribute("aria-pressed", "true");
  // groupBy: field without groupField is an error until the field is given.
  await expect(panel.locator('[data-field="with.groupField"]')).toBeVisible();
  await expect(panel.locator('[data-field="with.groupSize"]')).toHaveCount(0);
  await group.getByRole("button", { name: "By size" }).click();
  await expect(panel.locator('[data-field="with.groupSize"]')).toBeVisible();
  await expect(panel.locator('[data-field="with.groupField"]')).toHaveCount(0);

  // R on the link to done: done gets the records per run, runs becomes main.
  const [, done, , runs] = labels(page);
  await page.getByTestId("link-2").click();
  await page.keyboard.press("r");
  await expect(done).toHaveText("results");
  await expect(runs).toHaveText("main");
});
