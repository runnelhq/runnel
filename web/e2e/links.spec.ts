import { expect, test, type Page } from "@playwright/test";
import { choose } from "./editor";

// The results of the links after a run (E23d2, mockup design/mockups/e23d-links.html): line form and
// sign per result on the canvas, the legend, the card of a link with the value of its condition and its
// parts, a skipped step and a join in the tab "Data", and a run from the history (derived, without values).
// Against a copy of examples/hello of its own, so that the last run started in the editor is that of the test.
test.use({ baseURL: "http://127.0.0.1:7393" });
test.describe.configure({ mode: "serial" });

const path = "workflows/links.workflow.yaml";
// Like the mockup: save fails, alert handles it, notify is skipped, report runs through alert (join: all).
const workflow = `kind: Workflow
apiVersion: runnel/v1
description: links
parameters:
  - name: DRY_RUN
    type: bool
    default: "false"
actions:
  - id: start
    type: core.start
  - id: fetch
    type: core.script
    with:
      script: "return { count: 12 };"
  - id: save
    type: core.script
    with:
      script: throw new Error("entry 7 is broken")
  - id: no-import
    type: core.log
    with:
      message: nothing to import
  - id: notify
    type: core.log
    with:
      message: imported
  - id: alert
    type: core.log
    with:
      message: import failed
  - id: report
    type: core.log
    join: all
    with:
      message: report
links:
  - { from: start, to: fetch }
  - { from: fetch, to: save, when: "{{ result.output.count > 0 && !params.DRY_RUN }}" }
  - { from: fetch, to: no-import, when: "{{ result.output.count == 0 || params.DRY_RUN }}" }
  - { from: save, to: notify }
  - { from: save, to: alert, when: failure }
  - { from: notify, to: report }
  - { from: alert, to: report, when: always }
layout:
  start: { x: 0, y: 0 }
  fetch: { x: 260, y: 0 }
  save: { x: 520, y: 0 }
  no-import: { x: 520, y: 200 }
  notify: { x: 780, y: 0 }
  alert: { x: 780, y: 200 }
  report: { x: 1040, y: 100 }
`;

test.beforeAll(async ({ request }) => {
  expect((await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data: workflow })).ok()).toBe(true);
});

const node = (page: Page, id: string) => page.getByTestId(`node-${id}`);
const outcome = (page: Page, i: number) => page.getByTestId(`link-outcome-${i}`);
const card = (page: Page) => page.getByTestId("link-card");
const data = (page: Page) => page.getByTestId("data");

async function open(page: Page) {
  await page.goto("/");
  await page.getByRole("tree").getByText("links.workflow.yaml", { exact: true }).click();
  await expect(node(page, "fetch")).toBeVisible();
}

/** Runs the workflow and waits for its end; the first run of a page asks for the values. */
async function run(page: Page, first = true) {
  await page.getByRole("button", { name: "Run", exact: true }).click();
  if (first) await page.getByRole("dialog", { name: "Run links.workflow.yaml" }).getByRole("button", { name: "Run" }).click();
  await expect(page.getByTestId("run-status")).toContainText("Last run succeeded", { timeout: 10_000 });
}

test("marks followed, not followed and not evaluated links, with a legend that can be hidden", async ({ page }) => {
  await open(page);
  await run(page);
  const result = (i: number) => page.getByTestId(`link-${i}`);
  await expect(result(0)).toHaveAttribute("data-result", "followed");
  await expect(result(1)).toHaveAttribute("data-result", "followed");
  await expect(outcome(page, 1)).toHaveText("true");
  await expect(result(2)).toHaveAttribute("data-result", "not followed");
  await expect(outcome(page, 2)).toHaveText("⊘false");
  await expect(result(3)).toHaveAttribute("data-result", "not followed");
  await expect(outcome(page, 3)).toHaveText("⊘");
  await expect(outcome(page, 3)).toHaveAttribute("data-tip", /⊘ Not followed · On success, but save failed/);
  await expect(result(5)).toHaveAttribute("data-result", "not evaluated");
  await expect(outcome(page, 5)).toHaveText("–");
  // Followed links of success, failure and always have no sign: the status of the source tells it.
  for (const i of [0, 4, 6]) await expect(outcome(page, i)).toHaveCount(0);

  // The panel of the workflow counts the links by result.
  const counts = page.getByTestId("workflow-run");
  await expect(counts).toContainText("✔ Succeeded in the last run");
  await expect(counts.getByRole("table", { name: "Links in the last run" })).toContainText("✔ Followed4 links⊘ Not followed2 links– Not evaluated1 link");

  // The legend: shown, hidden with ×, remembered after a reload, back with "Legend".
  const legend = page.getByRole("note", { name: "Links in the last run" });
  await expect(legend).toContainText("Value of when");
  await legend.getByRole("button", { name: "Hide the legend" }).click();
  await expect(legend).toHaveCount(0);
  await open(page);
  await run(page, false);
  await expect(page.getByTestId("link-2")).toHaveAttribute("data-result", "not followed");
  await expect(legend).toHaveCount(0);
  await page.getByRole("button", { name: "Legend", exact: true }).click();
  await expect(legend).toBeVisible();
});

test("shows the card of a link with the value of its condition and its parts", async ({ page }) => {
  await open(page);
  await run(page);
  await outcome(page, 2).click();
  await expect(card(page)).toBeVisible();
  // A click on the sign opens the card, not the link menu (mockup E6b).
  await expect(page.getByRole("menu", { name: "Link" })).toHaveCount(0);
  await expect(card(page)).toContainText("⊘ Not followed");
  await expect(card(page)).toContainText("fetch → no-import");
  await expect(card(page)).toContainText("links[2]");
  await expect(card(page)).toContainText("{{ result.output.count == 0 || params.DRY_RUN }}= false");
  const values = page.getByTestId("link-values");
  await expect(values).toContainText("Values in the last run");
  await expect(values).toContainText("result.output.count == 0falseboolean");
  await expect(values).toContainText("└result.output.count12integer");
  await expect(values).toContainText("params.DRY_RUNfalseboolean");
  await expect(card(page)).toContainText("fetch✔ Succeeded");
  await expect(card(page)).toContainText("result is its result");

  // The link is selected: its panel names the result.
  await expect(page.getByTestId("link-ends")).toHaveText("fetch → no-import");
  await expect(page.getByTestId("link-run")).toContainText("⊘ Not followed in the last run");
  await expect(page.getByTestId("link-run")).toContainText("Condition = false · fetch succeeded");

  // Esc closes the card; "Show details" opens it again; "Show data of fetch" shows its data.
  await page.keyboard.press("Escape");
  await expect(card(page)).toHaveCount(0);
  await page.getByTestId("link-run").getByRole("button", { name: "Show details" }).click();
  await expect(card(page)).toContainText("fetch → no-import");
  await card(page).getByRole("button", { name: "Show data of fetch" }).click();
  await expect(page.getByTestId("data-head")).toContainText("fetch");
  await expect(page.getByTestId("data-status")).toHaveText("✔ Succeeded");

  // A link with a status: the sentence why instead of values.
  await outcome(page, 3).click();
  await expect(card(page)).toContainText("On success needs save to succeed; save failed after");
  await expect(page.getByTestId("link-values")).toHaveCount(0);
});

test("names the links of a skipped step in the tab Data and jumps to one", async ({ page }) => {
  await open(page);
  await run(page);
  await node(page, "notify").click();
  await expect(page.getByTestId("skipped-by")).toContainText("save → notify not followed: save failed");
  await page.getByTestId("last-run").getByRole("button", { name: "Show data" }).click();
  await expect(page.getByTestId("data-status")).toHaveText("– Skipped");
  await expect(data(page)).toContainText("Not run: no incoming link was followed");
  const row = data(page).getByTestId("incoming-link");
  await expect(row).toHaveCount(1);
  await expect(row).toContainText("save → notify");
  await expect(row).toContainText("On success · ⊘ Not followed");
  await expect(row).toContainText(/save ✖ failed after .* – the link needs it to succeed/);
  await expect(data(page)).toContainText("Its outgoing link notify → report was therefore not evaluated (–); report still ran through alert → report.");
  await row.getByRole("button", { name: "Show link" }).click();
  await expect(card(page)).toContainText("save → notify");
  await expect(page.getByTestId("link-ends")).toHaveText("save → notify");
});

test("shows the incoming links of a join and the link that started it", async ({ page }) => {
  await open(page);
  await run(page);
  await node(page, "report").click();
  await expect(page.getByTestId("started-by")).toHaveText("Started by alert → report");
  await page.getByTestId("last-run").getByRole("button", { name: "Show data" }).click();
  await expect(page.getByTestId("data-head")).toContainText("started by alert → report");
  const incoming = page.getByTestId("incoming-links");
  await expect(incoming).toContainText("join: all");
  const rows = incoming.getByTestId("incoming-link");
  await expect(rows).toHaveCount(2);
  await expect(rows.first()).toHaveAttribute("data-started", "true");
  await expect(rows.first()).toContainText("alert → report");
  await expect(rows.first()).toContainText("Always · ✔ Followed");
  await expect(rows.first()).toContainText("started this step");
  await expect(rows.nth(1)).toContainText("– Not evaluated");
  await expect(rows.nth(1)).toContainText("notify was skipped, so the link did not count for the join");
  await expect(incoming).toContainText("result is the result of alert, the step whose link started it.");
});

test("derives the results of a run from the history, without values", async ({ page, request }) => {
  const res = await request.post("/api/v1/runs", { data: { path, environment: "dev" } });
  const id = ((await res.json()) as { id: string }).id;
  await expect.poll(async () => ((await (await request.get(`/api/v1/runs/${id}`)).json()) as { status: string }).status).not.toBe("running");

  await page.goto("/");
  await page.getByRole("button", { name: /^Runs/ }).click();
  const view = page.getByTestId("runs-view");
  await choose(view.getByRole("combobox", { name: "File" }), path);
  // The newest run is that of the test.
  await view.getByRole("row").filter({ hasText: "links.workflow.yaml" }).first().click();
  await page.getByTestId("run-details").getByRole("button", { name: "Open on canvas" }).click();
  await expect(page.getByTestId("run-info")).toBeVisible();

  const legend = page.getByRole("note", { name: "Links in this run" });
  await expect(legend).toBeVisible();
  await expect(legend).not.toContainText("Value of when");
  await expect(page.getByTestId("link-2")).toHaveAttribute("data-result", "not followed");
  await expect(outcome(page, 2)).toHaveText("⊘");
  await expect(outcome(page, 1)).toHaveCount(0);
  await expect(outcome(page, 5)).toHaveText("–");

  await outcome(page, 2).click();
  await expect(page.getByTestId("link-values")).toContainText("Not kept for this run");
  await expect(card(page)).not.toContainText("= false");
  await expect(card(page).getByRole("button", { name: /Show data of/ })).toHaveCount(0);
  await expect(page.getByTestId("link-run")).toContainText(`⊘ Not followed in run ${id.slice(0, 12)}`);
  await expect(page.getByTestId("link-run")).toContainText("Derived from the status of the steps");
});
