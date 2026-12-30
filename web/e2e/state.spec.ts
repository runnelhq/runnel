import type { APIRequestContext, Page } from "@playwright/test";
import { expect, test } from "./copy";
import { choose } from "./editor";

// The state between runs in the editor (mockups design/mockups/s104c2-state.html and s165-state-usage.html), on the copy of
// examples/hello of the worker.
test.describe.configure({ mode: "serial" });

const path = "workflows/keep.workflow.yaml";
const text = `kind: Workflow
apiVersion: runnel/v1
parameters:
  - { name: N, type: int, default: 1 }
  - { name: KEY, default: list.n }
actions:
  - { id: start, type: core.start }
  - { id: last, type: core.get-state, with: { key: "\${KEY}", type: int, default: 0 } }
  - { id: say, type: core.log, with: { message: "last is {{ results.last.output.value }}" } }
  - { id: keep, type: core.set-state, with: { key: "\${KEY}", value: "{{ params.N }}" } }
links:
  - { from: start, to: last }
  - { from: last, to: say }
  - { from: say, to: keep }
`;

// Fixed keys: two files set prices.etag, and orders.chagned is a typo.
const other = "workflows/keep-too.workflow.yaml";
const keys = "workflows/keys.workflow.yaml";
const fixed: Record<string, string> = {
  [keys]: `kind: Workflow
apiVersion: runnel/v1
actions:
  - { id: start, type: core.start }
  - { id: etag, type: core.get-state, with: { key: prices.etag } }
  - id: since
    type: core.get-state
    with:
      key: orders.chagned
      type: datetime
  - { id: remember, type: core.set-state, with: { values: [{ key: prices.etag, value: a }, { key: orders.changed, value: b }] } }
links:
  - { from: start, to: etag }
  - { from: etag, to: since }
  - { from: since, to: remember }
`,
  [other]: `kind: Workflow
apiVersion: runnel/v1
actions:
  - { id: start, type: core.start }
  - { id: tag, type: core.set-state, with: { key: prices.etag, value: c } }
links:
  - { from: start, to: tag }
`,
};

async function clear(request: APIRequestContext) {
  const { values } = (await (await request.get("/api/v1/state")).json()) as { values: { key: string; environment: string; rev: number }[] };
  for (const v of values) await request.delete(`/api/v1/state/${v.key}?environment=${v.environment}&rev=${v.rev}`);
}

let run: (n: string, environment: string, key?: string) => Promise<string[]>;
test.beforeEach(async ({ request }) => {
  await clear(request); // values of other files of the worker
  await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data: text });
  run = async (N, environment, KEY = "list.n") => {
    const res = await request.post("/api/v1/runs", { data: { path, environment, state: "save", params: { N, KEY } } });
    expect(res.status(), await res.text()).toBe(201);
    const { id } = (await res.json()) as { id: string };
    let log: string[] = [];
    await expect
      .poll(async () => {
        const d = (await (await request.get(`/api/v1/runs/${id}`)).json()) as { status: string; log: { message: string }[] };
        log = d.log.map((l) => l.message);
        return d.status;
      })
      .toBe("succeeded");
    return log;
  };
});
test.afterEach(async ({ request }) => {
  for (const p of [path, keys, other]) await request.delete(`/api/v1/files/${p}`, { headers: { "If-Match": "*" } });
  await clear(request);
});

async function openState(page: Page) {
  await page.goto("/");
  await page.getByRole("banner").getByRole("button", { name: "State", exact: true }).click();
  return page.getByTestId("state-view");
}

test("the state lists, changes and deletes values", async ({ page }) => {
  const view = await openState(page);
  await expect(view.getByText("No values yet")).toBeVisible();

  // Values of a run appear without reloading, by environment.
  await run("7", "prod");
  await run("3", "dev");
  await run("4", "dev", "other");
  const rows = view.getByRole("table", { name: "State" }).getByRole("row").filter({ hasText: "set by 1 · read by 1" });
  await expect(rows).toHaveCount(3);
  await expect(page.getByTestId("file-summary")).toHaveText("3 values");
  await view.getByRole("textbox", { name: "Search keys" }).fill("LIST");
  await expect(rows).toHaveCount(2);
  await choose(view.getByRole("combobox", { name: "Environment" }), "=prod");
  await expect(rows).toHaveCount(1);

  await rows.click();
  const details = view.getByTestId("state-details");
  const field = details.getByRole("textbox", { name: "Value" });
  await expect(field).toHaveValue("7");
  await expect(details.getByRole("button", { name: "Save" })).toBeDisabled();
  await field.fill("many");
  await field.press("Enter");
  await expect(details.getByRole("alert")).toContainText("many");
  await field.fill("20");
  await details.getByRole("button", { name: "Save" }).click();
  await expect(details.getByText("by hand")).toBeVisible();
  await expect(details.getByRole("alert")).toHaveCount(0);
  expect(await run("8", "prod")).toContain("last is 20");
  await expect(field).toHaveValue("8");

  await details.getByRole("button", { name: "Delete…" }).click();
  await expect(details.getByText("Delete list.n for prod?")).toBeVisible();
  await details.getByRole("button", { name: "Cancel" }).click();
  await details.getByRole("button", { name: "Delete…" }).click();
  await details.getByRole("button", { name: "Delete", exact: true }).click();
  await expect(view.getByText("list.n was deleted.")).toBeVisible();
  expect(await run("1", "prod")).toContain("last is 0");
});

test("a value that a run changes in the meantime is not replaced unasked", async ({ page }) => {
  await run("7", "prod");
  const view = await openState(page);
  await view.getByRole("row").filter({ hasText: "list.n" }).click();
  const details = view.getByTestId("state-details");
  const field = details.getByRole("textbox", { name: "Value" });
  await field.fill("5");
  await run("9", "prod");
  await expect(details.getByText("Changed in the meantime")).toBeVisible();
  await expect(details.getByText("A run has stored 9")).toBeVisible();
  await expect(field).toHaveValue("5");
  await details.getByRole("button", { name: "Discard" }).click();
  await expect(field).toHaveValue("9");

  // Also if the editor does not know yet: the server refuses the save.
  await page.route("**/api/v1/state", (route) => route.abort());
  await field.fill("5");
  await run("10", "prod");
  const refused = page.waitForResponse((r) => r.request().method() === "PUT" && r.status() === 409);
  await details.getByRole("button", { name: "Save" }).click();
  await refused;
  await page.unroute("**/api/v1/state");
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect(details.getByText("A run has stored 10")).toBeVisible();
  await details.getByRole("button", { name: "Save again" }).click();
  await expect(details.getByText("by hand")).toBeVisible();
  expect(await run("1", "prod")).toContain("last is 5");
});

test("Show the run opens the run that stored the value", async ({ page }) => {
  await run("7", "prod");
  const view = await openState(page);
  await view.getByRole("row").filter({ hasText: "list.n" }).click();
  await view.getByRole("button", { name: "Show the run" }).click();
  await expect(page.getByTestId("runs-view").getByTestId("run-details")).toContainText("keep.workflow.yaml");
  await expect(view).toBeHidden();
});

test("the state shows where a key is used and what is odd", async ({ page, request }) => {
  for (const [p, data] of Object.entries(fixed)) await request.put(`/api/v1/files/${p}`, { headers: { "If-Match": "*" }, data });
  await request.delete(`/api/v1/files/${path}`, { headers: { "If-Match": "*" } }); // its computed keys fit every key
  await request.post("/api/v1/runs", { data: { path: other, environment: "prod", state: "save" } });
  const view = await openState(page);
  const table = view.getByRole("table", { name: "State" });
  await expect(table.getByText("1 value, 2 keys without a value")).toBeVisible();
  await expect(table.getByRole("row").filter({ hasText: "orders.changed" })).toContainText("not stored yet");
  await choose(view.getByRole("combobox", { name: "Show" }), "hints");
  await expect(table.getByRole("row").filter({ hasText: "orders.changed" })).toHaveCount(0);

  const details = view.getByTestId("state-details");
  await table.getByRole("row").filter({ hasText: "⚠ never set · read by 1" }).click();
  await expect(details.getByRole("note")).toContainText("Did you mean orders.changed?");
  await table.getByRole("row").filter({ hasText: "⚠ set by 2 · read by 1" }).click();
  await expect(details.getByRole("note")).toContainText("Set by two workflows");
  await expect(details.getByRole("textbox", { name: "Value" })).toHaveValue("c");
  await expect(details.getByTestId("state-uses").getByRole("listitem")).toHaveCount(3);

  // A file opens with the step selected; its field shows the same and leads back.
  await details.getByRole("button", { name: "keep-too.workflow.yaml" }).click();
  const panel = page.getByRole("region", { name: "Properties" });
  await expect(panel.getByRole("note")).toContainText("keep-too and keys replace each other's value.");
  await panel.getByRole("button", { name: "Show in State" }).click();
  await expect(details.getByRole("heading", { name: "prices.etag" })).toBeVisible();
});

test("the field for a key offers the keys of the project", async ({ page, request }) => {
  for (const [p, data] of Object.entries(fixed)) await request.put(`/api/v1/files/${p}`, { headers: { "If-Match": "*" }, data });
  await request.delete(`/api/v1/files/${path}`, { headers: { "If-Match": "*" } });
  await page.goto("/");
  await page.getByRole("tree").getByText("keys.workflow.yaml", { exact: true }).click();
  await page.getByTestId("node-since").click();
  const panel = page.getByRole("region", { name: "Properties" });
  await expect(panel.getByRole("note")).toContainText("Read, but never set");
  await panel.getByRole("button", { name: "Replace with orders.changed" }).click();
  await expect(panel.getByTestId("state-key")).toContainText("not stored yet");
  await expect(panel.getByRole("note")).toHaveCount(0);
  const field = panel.locator('[data-field="with.key"]').getByRole("textbox");
  await field.fill("");
  await field.pressSequentially("pr");
  const option = panel.getByRole("option", { name: "prices.etag" });
  await expect(option).toContainText("⚠ set by 2");
  await option.click();
  await expect(panel.getByRole("note")).toContainText("Set by two workflows");
});

test("the button State is only there where the state is used", async ({ page, request }) => {
  const button = page.getByRole("banner").getByRole("button", { name: "State", exact: true });
  await page.goto("/");
  await expect(button).toBeVisible();
  await request.delete(`/api/v1/files/${path}`, { headers: { "If-Match": "*" } });
  await page.reload();
  await expect(page.getByRole("banner").getByRole("button", { name: "Runs" })).toBeVisible();
  await expect(button).toHaveCount(0);
});
