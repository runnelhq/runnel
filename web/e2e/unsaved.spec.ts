import type { Page } from "@playwright/test";
import { expect, test } from "./copy";

// What was typed is never lost or skipped: without a connection, right before a run, with
// Ctrl+S twice, and when a file in the background cannot be saved. Against the server on a
// temporary copy of examples/hello (e2e/copy.ts, one per worker).
test.describe.configure({ mode: "serial" });

const url = (name: string) => `/api/v1/files/${name.endsWith("pipeline.yaml") ? "pipelines" : "workflows"}/${name}`;
const workflow = `kind: Workflow
apiVersion: runnel/v1
actions:
  - id: start
    type: core.start
  - id: say
    type: core.log
    with:
      message: OLD
links:
  - { from: start, to: say }
`;
const pipeline = `kind: Pipeline
apiVersion: runnel/v1
transforms:
  - id: read
    type: csv.input
    with:
      path: in.csv
`;

test.beforeEach(async ({ request }) => {
  await request.put(url("unsaved.workflow.yaml"), { headers: { "If-Match": "*" }, data: workflow });
  await request.put(url("unsaved.pipeline.yaml"), { headers: { "If-Match": "*" }, data: pipeline });
});

const field = (page: Page, key: string) => page.getByRole("region", { name: "Properties" }).locator(`[data-field="${key}"]`);

async function open(page: Page, name: string, node: string) {
  await page.goto("/");
  await page.getByRole("tree").getByText(name, { exact: true }).click();
  await page.getByTestId(`node-${node}`).click();
}

async function typeMessage(page: Page, text: string) {
  await field(page, "with.message").getByRole("textbox").click();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText(text);
}

test("an option that is on by default shows as on and can be switched off", async ({ page, request }) => {
  const saved = () => request.get(url("unsaved.pipeline.yaml")).then((r) => r.text());
  await open(page, "unsaved.pipeline.yaml", "read");
  const header = field(page, "with.header").getByRole("checkbox");
  await expect(header).toBeChecked();
  await header.click();
  await expect(header).not.toBeChecked();
  await page.keyboard.press("Control+s");
  await expect.poll(saved).toContain("header: false");
  await header.click();
  await expect(header).toBeChecked();
  await page.keyboard.press("Control+s");
  await expect.poll(saved).toBe(pipeline);
});

test("a change the server did not get is applied when saving", async ({ page, request }) => {
  await open(page, "unsaved.workflow.yaml", "say");
  await page.route("**/api/v1/workflows/edit", (route) => route.abort());
  await typeMessage(page, "NEW");
  await field(page, "with.message").getByRole("textbox").blur();
  // The change counts as unsaved, and saving without a connection keeps it.
  await expect(page.getByTestId("unsaved")).toBeVisible();
  await page.keyboard.press("Control+s");
  await expect(page.getByTestId("unsaved")).toBeVisible();
  await page.unroute("**/api/v1/workflows/edit");
  await page.keyboard.press("Control+s");
  await expect(page.getByTestId("unsaved")).toHaveCount(0);
  expect(await (await request.get(url("unsaved.workflow.yaml"))).text()).toBe(workflow.replace("OLD", "NEW"));
});

test("F5 right after typing asks to save before running", async ({ page }) => {
  await open(page, "unsaved.workflow.yaml", "say");
  await typeMessage(page, "NEW");
  await page.keyboard.press("F5");
  await expect(page.getByRole("alertdialog", { name: "Save before running?" })).toBeVisible();
});

test("Ctrl+S twice reports no conflict", async ({ page, request }) => {
  await open(page, "unsaved.workflow.yaml", "say");
  let puts = 0;
  await page.route(`**${url("unsaved.workflow.yaml")}`, async (route) => {
    if (route.request().method() === "PUT") {
      puts++;
      await new Promise((r) => setTimeout(r, 300));
    }
    await route.continue();
  });
  await typeMessage(page, "NEW");
  await page.keyboard.press("Control+s");
  await page.keyboard.press("Control+s");
  await page.keyboard.press("Control+s");
  await expect(page.getByTestId("unsaved")).toHaveCount(0);
  await page.waitForTimeout(700); // the later saves would answer by now
  await expect(page.getByRole("alertdialog")).toHaveCount(0);
  expect(puts).toBe(1);
  expect(await (await request.get(url("unsaved.workflow.yaml"))).text()).toBe(workflow.replace("OLD", "NEW"));
});

test("a file in the background that cannot be saved when closing comes to the front", async ({ page, request }) => {
  await open(page, "unsaved.workflow.yaml", "say");
  await typeMessage(page, "NEW");
  await field(page, "with.message").getByRole("textbox").blur();
  await expect(page.getByTestId("unsaved")).toBeVisible();
  await page.getByRole("tree").getByText("unsaved.pipeline.yaml", { exact: true }).click();
  // Changed elsewhere meanwhile: saving is a conflict.
  await request.put(url("unsaved.workflow.yaml"), { headers: { "If-Match": "*" }, data: workflow.replace("OLD", "OTHER") });
  const tab = page.getByRole("tab", { name: /unsaved\.workflow\.yaml/ });
  await tab.click({ button: "middle" });
  await page.getByRole("alertdialog", { name: "Save changes?" }).getByRole("button", { name: /^Save/ }).click();
  await expect(tab).toHaveAttribute("aria-selected", "true");
  await expect(page.getByRole("alertdialog", { name: "File changed outside the editor" })).toBeVisible();
});
