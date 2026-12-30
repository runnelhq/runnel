import { expect, test, type Page } from "@playwright/test";
import { choose, editorText, optionsOf } from "./editor";

// The join modes in the editor (E26, mockup design/mockups/e26-join.html): the chip with its symbol at a
// node whose join differs from the default of the project, the four choices with "Join timeout" in the
// properties panel, settings.defaultJoin in the form of project.yaml, and a step skipped by join
// allSucceeded in the tab "Data". Against a copy of examples/hello of its own: the test changes its
// project.yaml, and the last run started in the editor is that of the test.
test.use({ baseURL: "http://127.0.0.1:7391" });
test.describe.configure({ mode: "serial" });

const path = "workflows/nightly-report.workflow.yaml";
// Like the mockup: export-customers fails at once, export-orders succeeds later; build-report
// (allSucceeded) is skipped when the first link is not followed, its later link is ignored.
const workflow = `kind: Workflow
apiVersion: runnel/v1
description: nightly-report
actions:
  - id: start
    type: core.start
  - id: export-orders
    type: core.script
    with:
      script: "const t = Date.now(); while (Date.now() - t < 600) {} return { rows: 120 };"
  - id: export-customers
    type: core.script
    with:
      script: throw new Error("connection refused")
  - id: build-report
    type: core.log
    join: allSucceeded
    with:
      message: report
  - id: audit
    type: core.log
    join: each
    with:
      message: audit
  - id: alert
    type: core.log
    join: first
    with:
      message: export failed
  - id: notify
    type: core.log
    join: all
    with:
      message: done
links:
  - { from: start, to: export-orders }
  - { from: start, to: export-customers }
  - { from: export-orders, to: build-report }
  - { from: export-customers, to: build-report }
  - { from: export-orders, to: audit, when: always }
  - { from: export-customers, to: audit, when: always }
  - { from: export-orders, to: alert, when: failure }
  - { from: export-customers, to: alert, when: failure }
  - { from: build-report, to: notify, when: always }
  - { from: alert, to: notify, when: always }
layout:
  start: { x: 0, y: 200 }
  export-orders: { x: 260, y: 80 }
  export-customers: { x: 260, y: 320 }
  build-report: { x: 520, y: 0 }
  audit: { x: 520, y: 200 }
  alert: { x: 520, y: 400 }
  notify: { x: 780, y: 200 }
`;

let project = "";

test.beforeAll(async ({ request }) => {
  expect((await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data: workflow })).ok()).toBe(true);
  project = await (await request.get("/api/v1/files/project.yaml")).text();
});

const setDefaultJoin = async (page: Page, join: string | null) => {
  const text = join ? `${project}settings:\n  defaultJoin: ${join}\n` : project;
  expect((await page.request.put("/api/v1/files/project.yaml", { headers: { "If-Match": "*" }, data: text })).ok()).toBe(true);
};

const node = (page: Page, id: string) => page.getByTestId(`node-${id}`);
const chip = (page: Page, id: string) => node(page, id).getByTestId("join");
const panel = (page: Page) => page.getByRole("region", { name: "Properties" });
const field = (page: Page, key: string) => panel(page).locator(`[data-field="${key}"]`);
const data = (page: Page) => page.getByTestId("data");

async function open(page: Page) {
  await page.goto("/");
  await page.getByRole("tree").getByText("nightly-report.workflow.yaml", { exact: true }).click();
  await expect(node(page, "build-report")).toBeVisible();
}

async function yaml(page: Page) {
  await page.getByRole("button", { name: "YAML", exact: true }).click();
  const text = await editorText(page);
  await page.getByRole("button", { name: "Canvas", exact: true }).click();
  return text;
}

test("shows the chip of a join with its symbol only where it differs from the project default", async ({ page }) => {
  await open(page);
  await expect(chip(page, "build-report")).toHaveText("∧✔join: allSucceeded");
  await expect(chip(page, "build-report")).toHaveAttribute("data-tip", "Join: all succeeded – starts when every incoming link was followed; skipped as soon as one is not");
  await expect(chip(page, "audit")).toHaveText("⇉join: each");
  await expect(chip(page, "audit")).toHaveAttribute("data-tip", "Join: each – runs once for each incoming link that is followed");
  await expect(chip(page, "alert")).toHaveText("∨join: first");
  await expect(chip(page, "alert")).toHaveAttribute("data-tip", "Join: first – starts on the first incoming link that is followed");
  // notify sets join: all, the default of the project: no chip.
  await expect(chip(page, "notify")).toHaveCount(0);

  // With the default allSucceeded, build-report has none, and notify (join: all) has one.
  await setDefaultJoin(page, "allSucceeded");
  try {
    await open(page);
    await expect(chip(page, "notify")).toHaveText("∧join: all");
    await expect(chip(page, "notify")).toHaveAttribute("data-tip", "Join: all – starts once every incoming link is decided and at least one was followed");
    await expect(chip(page, "build-report")).toHaveCount(0);
    await expect(chip(page, "audit")).toHaveText("⇉join: each");
  } finally {
    await setDefaultJoin(page, null);
  }
});

test("chooses the join in the properties panel, with Join timeout for all and all succeeded", async ({ page }) => {
  await open(page);
  await node(page, "build-report").click();
  const join = panel(page).getByRole("group", { name: "Join" });
  await expect(join.getByRole("button")).toHaveText(["∧All", "∧✔All succeeded", "∨First", "⇉Each"]);
  await expect(join.getByRole("button", { name: "All succeeded" })).toHaveAttribute("aria-pressed", "true");
  await expect(join.getByRole("button", { name: "All succeeded" })).toHaveAttribute("data-tip", "Join: all succeeded – starts when every incoming link was followed; skipped as soon as one is not");
  await expect(field(page, "join")).toContainText(
    "All succeeded: starts only when every incoming link is followed; if one is not (e.g. its source failed), the action is skipped. All also starts when some links were not followed.",
  );
  await expect(panel(page).getByRole("button", { name: /^Execution/ })).toContainText("join all succeeded");

  // Join timeout: below the choice, written like Timeout, also with a variable.
  await expect(field(page, "joinTimeout")).toContainText("Longest wait after the first incoming link, e.g. 30m; then the action fails. Empty: no limit");
  const timeout = field(page, "joinTimeout").getByRole("textbox");
  await timeout.fill("${JOIN_WAIT}");
  await timeout.press("Tab");
  await expect.poll(() => yaml(page)).toContain("    join: allSucceeded\n    with:\n      message: report\n    joinTimeout: ${JOIN_WAIT}\n");

  // First and Each: no Join timeout; All: back.
  await node(page, "build-report").click();
  await join.getByRole("button", { name: "First" }).click();
  await expect(field(page, "joinTimeout")).toHaveCount(0);
  await expect.poll(() => yaml(page)).toContain("    join: first\n");
  await node(page, "build-report").click();
  await join.getByRole("button", { name: "Each" }).click();
  await expect(field(page, "joinTimeout")).toHaveCount(0);
  await join.getByRole("button", { name: "All", exact: true }).click();
  await expect(field(page, "joinTimeout")).toBeVisible();
  await expect(field(page, "join")).toContainText("When several incoming links apply");
  await expect.poll(() => yaml(page)).toContain("    join: all\n");
});

test("sets the join of all workflows in project.yaml, with the modes explained", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("tree").getByText("project.yaml", { exact: true }).click();
  const form = page.getByTestId("settings-form");
  await form.getByRole("button", { name: "Defaults and limits" }).click();
  const select = form.locator('[data-field="settings.defaultJoin"]').getByRole("combobox");
  expect(await optionsOf(select)).toEqual([
    "Not set (all)",
    "∧ all every incoming link decided",
    "∧✔ allSucceeded every incoming link followed, else skipped",
    "∨ first the first link that arrives",
    "⇉ each once for each link",
  ]);
  const modes = form.getByTestId("join-modes").getByRole("row");
  await expect(modes).toHaveText([
    "∧allWaits until every incoming link is decided; starts if at least one was followed.",
    "∧✔allSucceededStarts only if every incoming link was followed. If one is not (e.g. its source failed), the action is skipped.",
    "∨firstStarts on the first incoming link that is followed.",
    "⇉eachRuns once for each incoming link that is followed.",
  ]);
  await expect(form.locator('[data-field="settings.defaultJoin"]')).toContainText("Applies to all workflows of the project; an action with its own join keeps it.");
  await choose(select, "allSucceeded");
  await page.getByRole("button", { name: "YAML", exact: true }).click();
  await expect.poll(() => editorText(page)).toContain("settings:\n  defaultJoin: allSucceeded\n");
});

test("explains a step skipped by join allSucceeded", async ({ page }) => {
  await open(page);
  await page.getByRole("button", { name: "Run", exact: true }).click();
  await page.getByRole("dialog", { name: "Run nightly-report.workflow.yaml" }).getByRole("button", { name: "Run" }).click();
  await expect(page.getByTestId("run-status")).toContainText("Last run succeeded", { timeout: 10_000 });
  await expect(node(page, "build-report")).toHaveAttribute("data-run", "skipped");

  await node(page, "build-report").click();
  const last = page.getByTestId("last-run");
  await expect(last).toContainText("– Skipped in the last run");
  await expect(last.getByTestId("skip-reason")).toHaveText("join allSucceeded: an incoming link did not fire");
  await expect(last.getByTestId("skipped-by")).toContainText("export-customers → build-report not followed: export-customers failed");

  await last.getByRole("button", { name: "Show data" }).click();
  await expect(page.getByTestId("data-status")).toHaveText("– Skipped");
  await expect(data(page)).toContainText("Not run: an incoming link was not followed");
  await expect(data(page)).toContainText("With ∧✔join: allSucceeded the step starts only when every incoming link is followed. It was skipped as soon as one was not:");
  const rows = data(page).getByTestId("incoming-link");
  await expect(rows).toHaveCount(2);
  await expect(rows.nth(0)).toContainText("export-customers → build-report");
  await expect(rows.nth(0)).toContainText("On success · ⊘ Not followed");
  await expect(rows.nth(0)).toContainText(/export-customers ✖ failed after .* – the link needs it to succeed/);
  await expect(rows.nth(1)).toContainText("export-orders → build-report");
  await expect(rows.nth(1)).toContainText("On success · ✔ Followed");
  await expect(rows.nth(1)).toContainText(/export-orders ✔ succeeded after .* – after the step was skipped, so it was ignored/);
  await expect(data(page)).toContainText(
    "Its outgoing link build-report → notify was therefore not evaluated (–); notify still ran through alert → notify. To start it when some links are not followed, set Join to All.",
  );
});
