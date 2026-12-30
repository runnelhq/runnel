import type { Page } from "@playwright/test";
import { expect, test } from "./copy";
import { choose, editorText, expectChosen } from "./editor";

// After triggers in the editor (mockup design/mockups/s74d-after.html, ADR 0035): the type in
// the form with the run it waits for, the states and the chain of runs, a cycle at its field,
// "New → Trigger" and the links between runs in the list of runs. Against the server on a
// temporary copy of examples/hello (e2e/copy.ts, one per worker) that runs the triggers.
test.describe.configure({ mode: "serial" });

const workflow = (name: string) => `kind: Workflow
apiVersion: runnel/v1
description: ${name}
actions:
  - id: start
    type: core.start
  - id: log
    type: core.log
    with:
      message: ${name}
links:
  - { from: start, to: log }
`;

const source = "workflows/e2e-after-src.workflow.yaml";
const target = "workflows/e2e-after-dst.workflow.yaml";
const trigger = "triggers/e2e-after-dst.trigger.yaml";
const back = "triggers/e2e-after-back.trigger.yaml";
const ticker = "triggers/e2e-after-tick.trigger.yaml";
const created = "triggers/e2e-after-new.trigger.yaml";

const afterText = `kind: Trigger
apiVersion: runnel/v1
description: e2e-after-dst
type: after
workflow: e2e-after-dst
with:
  workflow: e2e-after-src
  status: [succeeded, failed]
`;

const files: Record<string, string> = {
  [source]: workflow("e2e-after-src"),
  [target]: workflow("e2e-after-dst"),
  "pipelines/e2e-after.pipeline.yaml": `kind: Pipeline
apiVersion: runnel/v1
transforms:
  - { id: rows, type: core.generate-rows, with: { count: 1 } }
`,
  [trigger]: afterText,
};

const put = (request: import("@playwright/test").APIRequestContext, path: string, data: string) =>
  request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data });

test.beforeEach(async ({ request }) => {
  for (const [path, data] of Object.entries(files)) expect((await put(request, path, data)).ok()).toBe(true);
});

test.afterAll(async ({ request }) => {
  for (const path of [...Object.keys(files), back, ticker, created]) await request.delete(`/api/v1/files/${path}`, { headers: { "If-Match": "*" } });
});

const open = async (page: Page, name: string) => {
  await page.goto("/");
  await page.getByRole("tree").getByText(name, { exact: true }).click();
  return page.getByTestId("trigger-form");
};
const yaml = async (page: Page) => {
  await page.getByRole("button", { name: "YAML", exact: true }).click();
  const text = await editorText(page);
  await page.getByRole("button", { name: "Form", exact: true }).click();
  return text;
};

test("shows the run it waits for, the states and the chain of runs", async ({ page }) => {
  const form = await open(page, "e2e-after-dst.trigger.yaml");
  await expect(form).toContainText("Trigger · After a run");
  await expect(form.getByRole("radio", { name: /After a run/ })).toHaveAttribute("aria-checked", "true");
  await expect(form.getByTestId("trigger-state")).toContainText("Starts when a run of workflow e2e-after-src ends");

  const waitFor = form.locator('[data-field="with.workflow"]');
  await expect(waitFor.getByRole("radio", { name: "Workflow" })).toHaveAttribute("aria-checked", "true");
  await expectChosen(waitFor.getByRole("combobox"), "e2e-after-src");
  await expect(waitFor.getByRole("button", { name: "Open" })).toBeVisible();

  // The states as toggles: one more adds it to the list, none left removes status.
  const states = form.locator('[data-field="with.status"]');
  await expect(states.getByRole("checkbox", { name: /succeeded/ })).toBeChecked();
  await expect(states.getByRole("checkbox", { name: /cancelled/ })).not.toBeChecked();
  await expect(states).toContainText("None chosen: succeeded.");
  await states.getByRole("checkbox", { name: /cancelled/ }).click();
  await expect.poll(() => yaml(page)).toContain("  status: [succeeded, failed, cancelled]\n");
  for (const s of ["succeeded", "failed", "cancelled"]) {
    await states.getByRole("checkbox", { name: new RegExp(s) }).click();
    await expect(states.getByRole("checkbox", { name: new RegExp(s) })).not.toBeChecked();
  }
  expect(await yaml(page)).not.toContain("status");

  // The chain: the run it waits for, this trigger, its target highlighted.
  const chain = form.getByTestId("after-chain");
  await expect(chain).toContainText("Chain of runs – started by triggers of this project, at most 10 runs");
  await expect(chain).toContainText("e2e-after-src→e2e-after-dst→e2e-after-dst");
  await expect(chain.locator("[data-me]")).toHaveText("e2e-after-dst");
  await expect(chain).toContainText("e2e-after-src is started by no other trigger of this project");

  // trigger.run in the parameters and in the reference.
  await expect(form.locator('[data-field="params"]')).toContainText("In an after trigger {{ … }} may use trigger.run, the run that ended");
  await expect(page.getByRole("group", { name: "trigger.run in params" })).toContainText("The run that ended; nil with Run of the trigger");

  // A pipeline instead: the kind first, then the name; the workflow goes.
  await waitFor.getByRole("radio", { name: "Pipeline" }).click();
  const pipeline = form.locator('[data-field="with.pipeline"]').getByRole("combobox");
  await expectChosen(pipeline, "");
  await choose(pipeline, "e2e-after");
  await expect.poll(() => yaml(page)).toContain("  pipeline: e2e-after\n");
  expect(await yaml(page)).not.toContain("  workflow: e2e-after-src");
  await expect(form.getByTestId("trigger-state")).toContainText("Starts after saving");
});

// Two after triggers that start each other: the check names the cycle at the field and the
// other trigger, the chain shows it in red.
test("shows a cycle at the field and in the chain", async ({ page, request }) => {
  await put(request, back, afterText.replace("description: e2e-after-dst", "description: e2e-after-back").replace("workflow: e2e-after-dst\n", "workflow: e2e-after-src\n").replace("  workflow: e2e-after-src\n", "  workflow: e2e-after-dst\n"));
  const form = await open(page, "e2e-after-dst.trigger.yaml");
  const cycle = form.getByTestId("after-cycle");
  await expect(cycle).toContainText("Runs would start each other without end: workflow e2e-after-src → workflow e2e-after-dst → workflow e2e-after-src.");
  await expect(cycle).toContainText("Remove one of the after triggers of this cycle: this one or e2e-after-back.");
  const chain = form.getByTestId("after-chain");
  await expect(chain).toContainText("Chain of runs – a cycle");
  await expect(chain).toContainText("↻");
  await cycle.getByRole("button", { name: "e2e-after-back" }).click();
  await expect(page.getByRole("heading", { name: "e2e-after-back" })).toBeVisible();
  await request.delete(`/api/v1/files/${back}`, { headers: { "If-Match": "*" } });
});

test("creates an after trigger with the run it waits for", async ({ page, request }) => {
  await page.goto("/");
  await page.getByRole("button", { name: "New", exact: true }).click();
  await page.getByRole("menu", { name: "New" }).getByRole("menuitem", { name: /^Trigger/ }).click();
  const dialog = page.getByRole("dialog", { name: "New trigger" });
  await dialog.getByRole("textbox", { name: "Name" }).fill("e2e-after-new");
  await dialog.getByRole("radio", { name: /After a run/ }).click();
  await expect(dialog).toContainText("Starts after each run of it that succeeded");
  await choose(dialog.getByRole("combobox", { name: "Wait for" }), "workflow:e2e-after-src");
  await choose(dialog.getByRole("combobox", { name: "Starts" }), "workflow:e2e-after-dst");
  await dialog.getByRole("button", { name: "Create" }).click();
  await expect(page.getByTestId("trigger-form")).toContainText("Trigger · After a run");
  const text = await (await request.get(`/api/v1/files/${created}`)).text();
  expect(text).toBe("kind: Trigger\napiVersion: runnel/v1\ntype: after\nworkflow: e2e-after-dst\nenabled: false\nwith:\n  workflow: e2e-after-src\n");
});

test("a new trigger waits for the files of the project", async ({ page }) => {
  let answer = () => {};
  const asked = new Promise<void>((resolve) => (answer = resolve));
  await page.route("**/projects/current/tree", async (route) => {
    await asked;
    await route.continue();
  });
  await page.goto("/");
  await page.getByRole("button", { name: "New", exact: true }).click();
  await page.getByRole("menu", { name: "New" }).getByRole("menuitem", { name: /^Trigger/ }).click();
  const starts = page.getByRole("dialog", { name: "New trigger" }).getByRole("combobox", { name: "Starts" });
  await expect(starts).toBeDisabled();
  answer();
  await expect(starts).toBeEnabled();
  await expect(starts).not.toHaveAttribute("data-value", "workflow:main"); // the project has none
  await choose(starts, "workflow:e2e-after-dst");
  await expectChosen(starts, "workflow:e2e-after-dst");
});

// A run of a trigger starts the after trigger; the list of runs links both ways, the form names
// the run whose end started the last one. The interval trigger runs every second until then.
test("links the runs of an after trigger both ways", async ({ page, request }) => {
  await put(request, ticker, "kind: Trigger\napiVersion: runnel/v1\ntype: interval\nworkflow: e2e-after-src\nwith:\n  every: 1s\n");
  type Run = { id: string; parent?: string; status: string };
  const afterRuns = async () => {
    const res = await request.get(`/api/v1/runs?${new URLSearchParams({ path: target, trigger: "after:e2e-after-dst" })}`);
    return ((await res.json()) as { runs?: Run[] }).runs ?? [];
  };
  await expect.poll(async () => (await afterRuns()).some((r) => r.status === "succeeded" && r.parent), { timeout: 20_000 }).toBe(true);
  await request.delete(`/api/v1/files/${ticker}`, { headers: { "If-Match": "*" } });

  // The form: the last start and the run whose end started it; a click shows that run.
  const form = await open(page, "e2e-after-dst.trigger.yaml");
  const state = form.getByTestId("trigger-state");
  await expect(state).toContainText("Last run ✔");
  const parent = state.getByRole("button", { name: /…/ });
  const title = (await parent.getAttribute("data-tip"))!;
  await parent.click();
  const details = page.getByTestId("run-details");
  await expect(details.locator("dd").first()).toHaveText(title.replace("Show run ", ""));
  // The run that ended names the run it started, with the trigger.
  const relation = details.getByTestId("run-relation");
  await expect(relation).toContainText("started e2e-after-dst.workflow.yaml · ");
  await expect(relation).toContainText("(e2e-after-dst)");
  await relation.getByRole("button").first().click();
  await expect(relation).toContainText("after run e2e-after-src.workflow.yaml · ");

  // The chip in the list.
  const view = page.getByTestId("runs-view");
  await choose(view.getByRole("combobox", { name: "File" }), target);
  await expect(view.getByRole("table", { name: "Runs" }).getByRole("row").filter({ hasText: "e2e-after-dst.workflow.yaml" }).first()).toContainText("after:e2e-after-dst");
});
