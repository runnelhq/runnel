import type { Page } from "@playwright/test";
import { expect, test } from "./copy";

// What a run of the editor does with the state of the project (mockup
// design/mockups/s104c1-run-state.html), on the copy of examples/hello of the worker.
test.describe.configure({ mode: "serial" });

const path = "workflows/state.workflow.yaml";
const caller = "workflows/state-caller.workflow.yaml";
// A key of its own per run of the test: the copy of the worker keeps its state.
const text = (key: string) => `kind: Workflow
apiVersion: runnel/v1
actions:
  - { id: start, type: core.start }
  - { id: last, type: core.get-state, with: { key: ${key}, default: none } }
  - { id: say, type: core.log, with: { message: "last is {{ results.last.output.value }}" } }
  - { id: keep, type: core.set-state, with: { key: ${key}, value: stored } }
links:
  - { from: start, to: last }
  - { from: last, to: say }
  - { from: say, to: keep }
`;

test.beforeEach(async ({ request }, info) => {
  const put = (file: string, data: string) => request.put(`/api/v1/files/${file}`, { headers: { "If-Match": "*" }, data });
  await put(path, text(`k${Date.now()}.${info.repeatEachIndex}`));
  await put(caller, "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: call, type: core.run-workflow, with: { workflow: state } }\n");
});
test.afterEach(async ({ request }) => {
  for (const file of [caller, path]) await request.delete(`/api/v1/files/${file}`, { headers: { "If-Match": "*" } });
});

const open = (page: Page, name: string) => page.getByRole("tree").getByText(name, { exact: true }).click();
const dialog = (page: Page) => page.getByRole("dialog", { name: "Run state.workflow.yaml" });

async function runWith(page: Page, state: string) {
  await page.getByRole("button", { name: "Run with other values" }).click();
  await dialog(page).getByRole("radio", { name: state }).click();
  await dialog(page).getByRole("button", { name: "Run" }).click();
  await expect(dialog(page)).toHaveCount(0);
}

test("a run stores its state on request, reads it by default and can start empty", async ({ page }) => {
  await page.goto("/");
  await open(page, "state.workflow.yaml");
  const badge = page.getByTestId("run-state");

  await page.getByRole("button", { name: "Run with other values" }).click();
  await expect(dialog(page).getByRole("radio", { name: "Read only" })).toHaveAttribute("aria-checked", "true");
  await expect(dialog(page).getByText("This run stores nothing.")).toBeVisible();
  await dialog(page).getByRole("radio", { name: "Read and save" }).click();
  await expect(dialog(page).getByText("stored for the environment dev")).toBeVisible();
  await dialog(page).getByRole("button", { name: "Run" }).click();
  await expect(page.getByText(/state "k[\d.]+" saved/)).toBeVisible();
  await expect(page.getByText("last is none")).toBeVisible();
  await expect(badge).toHaveText("Saves state");

  // The choice is remembered: F5 runs without the dialog, also after a reload.
  await page.reload();
  await expect(badge).toHaveText("Saves state");
  await page.keyboard.press("F5");
  await expect(page.getByText("last is stored")).toBeVisible();

  await runWith(page, "Start empty");
  await expect(page.getByText("the run starts with an empty state")).toBeVisible();
  await expect(page.getByText("last is none")).toBeVisible();
  await expect(badge).toHaveText("Empty state");

  // A click on the badge opens the dialog.
  await badge.click();
  await dialog(page).getByRole("radio", { name: "Read only" }).click();
  await dialog(page).getByRole("button", { name: "Run" }).click();
  await expect(page.getByText(/not saved: run from the editor/)).toBeVisible();
  await expect(page.getByText("last is stored")).toBeVisible();
  await expect(badge).toHaveCount(0);
});

test("the choice is only there if the workflow or one it calls uses the state", async ({ page }) => {
  await page.goto("/");
  await open(page, "hello.workflow.yaml");
  await page.getByRole("button", { name: "Run with other values" }).click();
  await expect(page.getByRole("dialog").getByLabel("Environment")).toBeVisible();
  await expect(page.getByRole("radiogroup", { name: "State" })).toHaveCount(0);
  await page.getByRole("dialog").getByRole("button", { name: "Cancel" }).click();

  await open(page, "state-caller.workflow.yaml");
  await page.getByRole("button", { name: "Run with other values" }).click();
  await expect(page.getByRole("radiogroup", { name: "State" })).toBeVisible();
});
