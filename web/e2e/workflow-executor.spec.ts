import { readFileSync } from "node:fs";
import type { APIRequestContext, Page } from "@playwright/test";
import { expect, test } from "./copy";
import { expectChosen } from "./editor";

// A workflow executor on the canvas and in the panel (S25e2, after mockup design/mockups/s56b-mapping.html, states
// executor and exlink, like the pipeline executor): its workflow as a chip and a choice, the outputs results and
// outputs on the links, in the panel and in the link menu. Against the server on a temporary copy of examples/hello
// with the workflow executor of examples/pipelines.
test.describe.configure({ mode: "serial" });

const example = (path: string) => readFileSync(new URL(`../../examples/pipelines/${path}`, import.meta.url), "utf8");
const files: Record<string, string> = {
  "workflows/customer-check.workflow.yaml": example("workflows/customer-check.workflow.yaml"),
  "pipelines/customer-checks.pipeline.yaml": example("pipelines/customer-checks.pipeline.yaml"),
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
  await page.getByRole("treeitem", { name: "customer-checks.pipeline.yaml" }).click();
  await expect(page.getByTestId("node-checks")).toBeVisible();
};

test("a workflow executor names its workflow, labels its links and shows its outputs in the panel", async ({ page }) => {
  await open(page);
  const node = page.getByTestId("node-checks");
  await expect(node.getByTestId("mapped")).toHaveText("customer-check");
  // The links of checks: to checked, done, failed and runs.
  const [checked, done, failed, runs] = [1, 2, 3, 4].map((i) => page.getByTestId(`output-${i}`));
  await expect(checked).toHaveText("outputs");
  await expect(done).toHaveText("main");
  await expect(failed).toHaveCount(0);
  await expect(runs).toHaveText("results");

  await node.click();
  const panel = page.getByTestId("properties");
  await expectChosen(panel.locator('[data-field="with.workflow"]').getByRole("combobox"), "customer-check");
  await expect(panel.getByText("Declared by customer-check.workflow.yaml: KDNR (required), ORT")).toBeVisible();
  const outputs = panel.getByTestId("executor-outputs");
  await expectChosen(outputs.getByLabel("Output results"), "runs");
  await expectChosen(outputs.getByLabel("Output outputs"), "checked");
  await expect(outputs.getByLabel("Output rows")).toHaveCount(0);
  // No renames: the workflow gets no records.
  await expect(panel.getByRole("button", { name: /Fields in/ })).toHaveCount(0);
  await expect(panel.getByRole("group", { name: "Group" }).getByRole("button", { name: "Each record" })).toHaveAttribute("aria-pressed", "true");

  // O on the link to done: done gets the outputs, checked becomes main; its panel shows the fields of the outputs.
  await page.getByTestId("link-2").click();
  const menu = page.getByRole("menu", { name: "Link" });
  await expect(menu.getByRole("menuitemradio", { name: /outputs/ })).toBeVisible();
  await expect(menu.getByRole("menuitemradio", { name: /rows/ })).toHaveCount(0);
  await page.keyboard.press("o");
  await expect(done).toHaveText("outputs");
  await expect(checked).toHaveText("main");
  await page.getByTestId("link-2").click();
  await page.keyboard.press("Escape");
  const link = page.getByTestId("link-properties");
  await expect(link.getByRole("group", { name: "Output" }).getByRole("button", { name: "outputs" })).toHaveAttribute("aria-pressed", "true");
  await expect(link.getByTestId("fields")).toContainText("MESSAGE");
  await expect(link.getByTestId("fields")).toContainText("LETTERS");
});
