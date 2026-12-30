import type { Page } from "@playwright/test";
import { expect, test } from "./copy";
import { choose, expectChosen } from "./editor";

// Save a selection as a building block (mockup design/mockups/e45-extract.html): the dialog
// with fields, outputs, links and both files, saving, and a refused selection.
// Against the server on a temporary copy of examples/hello (e2e/copy.ts, one per worker).
test.describe.configure({ mode: "serial" });

const workflow = "workflows/extract.workflow.yaml";
const text = `kind: Workflow
apiVersion: runnel/v1
description: extract
parameters:
  - { name: NAME, type: string, default: world }
actions:
  - id: start
    type: core.start
  - id: first
    type: core.log
    with:
      message: "hello {{ params.NAME }}"
  - id: second
    type: core.log
    with:
      message: "after {{ results.first.status }}"
  - id: report
    type: core.log
    with:
      message: "{{ results.second.status }}"
links:
  - { from: start, to: first }
  - { from: first, to: second }
  - { from: second, to: report }
layout:
  start: { x: 0, y: 0 }
  first: { x: 240, y: 0 }
  second: { x: 480, y: 0 }
  report: { x: 720, y: 0 }
`;

test.beforeEach(async ({ request }) => {
  await request.put(`/api/v1/files/${workflow}`, { headers: { "If-Match": "*" }, data: text });
  await request.delete("/api/v1/files/actions/first-second.action.yaml", { headers: { "If-Match": "*" } });
});

test.afterAll(async ({ request }) => {
  await request.delete(`/api/v1/files/${workflow}`, { headers: { "If-Match": "*" } });
  await request.delete("/api/v1/files/actions/first-second.action.yaml", { headers: { "If-Match": "*" } });
});

async function openMenu(page: Page, ...ids: string[]) {
  await page.goto("/");
  await page.getByRole("tree").getByText("extract.workflow.yaml", { exact: true }).click();
  await expect(page.getByTestId(`node-${ids[0]}`)).toBeVisible();
  await page.getByTestId(`node-${ids[0]}`).click();
  for (const id of ids.slice(1)) await page.getByTestId(`node-${id}`).click({ modifiers: ["ControlOrMeta"] });
  await page.getByTestId(`node-${ids[ids.length - 1]}`).click({ button: "right" });
  await page.getByRole("menuitem", { name: /Save as building block/ }).click();
}

test("saves the selection as a building block", async ({ page, request }) => {
  await openMenu(page, "first", "second");
  const dialog = page.getByRole("dialog", { name: "Save as building block" });
  await expect(dialog.getByLabel("Name", { exact: true })).toHaveValue("first-second");
  await expect(dialog.getByLabel("Label", { exact: true })).toHaveValue("First second");
  // What was found: the parameter as a field, the status used later as an output, the links.
  await expect(dialog.getByText("{{ params.NAME }}").first()).toBeVisible();
  await expect(dialog.getByText("used by first · message")).toBeVisible();
  await expectChosen(dialog.getByRole("combobox", { name: "Type of params.NAME" }), "string");
  await expect(dialog.getByText("{{ results.second.status }}").first()).toBeVisible();
  await expect(dialog.getByText("was second → report")).toBeVisible();
  const preview = dialog.getByTestId("extract-preview");
  await expect(preview).toContainText("kind: Action");
  await expect(preview).toContainText("message: \"hello {{ with.name }}\"");

  // Another type, chosen with the keyboard; Escape closes the list, not the dialog.
  const type = dialog.getByRole("combobox", { name: "Type of params.NAME" });
  await type.press("Enter");
  await page.keyboard.press("Escape");
  await expect(dialog).toBeVisible();
  await choose(type, "number");
  await expect(preview).toContainText("type: number");
  await choose(type, "string");
  await expect(preview).not.toContainText("type: number");

  // Renaming the field changes the preview.
  await dialog.getByLabel("Name of params.NAME").fill("who");
  await expect(preview).toContainText("message: \"hello {{ with.who }}\"");
  // The changes of the workflow, with removed and added lines.
  await dialog.getByRole("tab", { name: /extract\.workflow\.yaml/ }).click();
  await expect(preview.locator('[data-kind="del"]').first()).toBeVisible();
  await expect(preview.locator('[data-kind="add"]', { hasText: "type: project.first-second" })).toBeVisible();

  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByRole("status")).toContainText("Created actions/first-second.action.yaml and put first-second in place of 2 actions");
  await expect(page.getByTestId("node-first-second")).toBeVisible();
  await expect(page.getByTestId("node-first")).toHaveCount(0);
  const saved = await (await request.get(`/api/v1/files/${workflow}`)).text();
  expect(saved).toContain("type: project.first-second");
  expect(saved).toMatch(/results\[["']first-second["']\]\.output\.status/);
  await expect(page.getByRole("tree").getByText("first-second.action.yaml", { exact: true })).toBeVisible();
  await page.getByRole("status").getByRole("button", { name: "Open building block" }).click();
  await expect(page.getByRole("tab", { name: /first-second\.action\.yaml/ })).toBeVisible();
});

test("cancel writes nothing", async ({ page, request }) => {
  await openMenu(page, "first", "second");
  const dialog = page.getByRole("dialog", { name: "Save as building block" });
  await expect(dialog.getByTestId("extract-preview")).toContainText("kind: Action");
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();
  expect((await request.get("/api/v1/files/actions/first-second.action.yaml")).status()).toBe(404);
  expect(await (await request.get(`/api/v1/files/${workflow}`)).text()).toBe(text);
});

test("refuses a selection with a gap and selects the missing action", async ({ page }) => {
  await openMenu(page, "first", "report");
  const refused = page.getByRole("alertdialog", { name: "Cannot save as building block" });
  await expect(refused.getByTestId("extract-reasons")).toContainText("second lies between the selected actions but is not selected");
  await refused.getByRole("button", { name: "Select second too" }).click();
  const dialog = page.getByRole("dialog", { name: "Save as building block" });
  await expect(dialog).toContainText("Moves the 3 selected actions");
  await expect(dialog.getByTestId("extract-preview")).toContainText("kind: Action");
  await dialog.getByRole("button", { name: "Cancel" }).click();
});

test("refuses the start action", async ({ page }) => {
  await openMenu(page, "start", "first");
  const refused = page.getByRole("alertdialog", { name: "Cannot save as building block" });
  await expect(refused).toContainText("start is the start of the workflow");
  await refused.getByRole("button", { name: "Close" }).click();
  await expect(refused).toBeHidden();
});
