import { readFileSync } from "node:fs";
import type { APIRequestContext, Page } from "@playwright/test";
import { expect, test } from "./copy";
import { expectChosen } from "./editor";

// A mapping on the canvas and in the panel (mockup design/mockups/s56b-mapping.html, states
// canvas and problems; S56c1): the pipeline as a chip with a button that opens it, the
// definition from the canvas (menu, F12, double-click), the renames as tables with an arrow
// and the outgoing fields with where they come from. Against the server on a temporary copy
// of examples/hello with the mapping of examples/pipelines.
test.describe.configure({ mode: "serial" });

const example = (name: string) => readFileSync(new URL(`../../examples/pipelines/pipelines/${name}`, import.meta.url), "utf8");
const files: Record<string, string> = {
  "pipelines/clean-city.pipeline.yaml": example("clean-city.pipeline.yaml"),
  "pipelines/customers-city.pipeline.yaml": example("customers-city.pipeline.yaml"),
  // Fields out with a name that does not reach core.to-result of clean-city.
  // A mapping that runs without files: four records with a city, through clean-city.
  "pipelines/e2e-run-city.pipeline.yaml": `kind: Pipeline
apiVersion: runnel/v1
transforms:
  - { id: gen, type: core.generate-rows, with: { count: 4, numberField: n } }
  - { id: place, type: core.calculate, with: { fields: [{ name: ort, value: " bonn " }] } }
  - id: city
    type: core.run-pipeline
    with:
      pipeline: clean-city
      input: [{ name: ort, as: city }]
  - { id: end, type: core.dummy }
links:
  - { from: gen, to: place }
  - { from: place, to: city }
  - { from: city, to: end }
`,
  "pipelines/e2e-broken-city.pipeline.yaml": example("customers-city.pipeline.yaml").replace("{ name: valid, as: hasCity }", "{ name: valide, as: hasCity }"),
};

const put = async (request: APIRequestContext, path: string, data: string) =>
  expect((await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data })).ok()).toBe(true);

test.beforeAll(async ({ request }) => {
  for (const [path, data] of Object.entries(files)) await put(request, path, data);
});

test.afterAll(async ({ request }) => {
  for (const path of Object.keys(files)) await request.delete(`/api/v1/files/${path}`, { headers: { "If-Match": "*" } });
});

const open = async (page: Page, name: string) => {
  await page.goto("/");
  await page.getByRole("treeitem", { name }).click();
  await expect(page.getByTestId("node-city")).toBeVisible();
};

test("a mapping shows and opens its pipeline from the canvas", async ({ page }) => {
  await open(page, "customers-city.pipeline.yaml");
  const node = page.getByTestId("node-city");
  await expect(node.getByTestId("mapped")).toHaveText("clean-city");
  const inner = page.getByRole("tab", { name: /clean-city\.pipeline\.yaml/ });
  const outer = page.getByRole("tab", { name: /customers-city\.pipeline\.yaml/ });

  // The button on the node …
  await node.getByTestId("open-mapped").click();
  await expect(inner).toHaveAttribute("aria-selected", "true");
  // … the context menu …
  await outer.click();
  await page.getByTestId("node-city").click({ button: "right" });
  await page.getByRole("menuitem", { name: /Open pipeline/ }).click();
  await expect(inner).toHaveAttribute("aria-selected", "true");
  // … F12 on the selected transform …
  await outer.click();
  await page.getByTestId("node-city").click();
  await page.keyboard.press("F12");
  await expect(inner).toHaveAttribute("aria-selected", "true");
  // … and a double-click; another transform has nothing to open.
  await outer.click();
  await page.getByTestId("node-read").click({ button: "right" });
  await expect(page.getByRole("menuitem", { name: /Open pipeline|Open definition/ })).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("node-read").getByTestId("mapped")).toHaveCount(0);
  await page.getByTestId("node-city").dblclick({ position: { x: 12, y: 12 } });
  await expect(inner).toHaveAttribute("aria-selected", "true");
});

test("a mapping shows its renames and outgoing fields in the panel", async ({ page }) => {
  await open(page, "customers-city.pipeline.yaml");
  await page.getByTestId("node-city").click();
  const panel = page.getByTestId("properties");
  await expectChosen(panel.getByRole("combobox", { name: /^Pipeline/ }), "clean-city");

  const fieldsIn = panel.getByTestId("list-input");
  await expect(fieldsIn.getByRole("columnheader")).toHaveText(["Field here", "Name in clean-city"]);
  await expect(panel.getByRole("button", { name: /Fields in/ })).toContainText("1 renamed");
  const fieldsOut = panel.getByTestId("list-output");
  await expect(fieldsOut.getByRole("columnheader")).toHaveText(["Field from clean-city", "Name here"]);
  await expect(panel.getByRole("button", { name: /Fields out/ })).toContainText("2 renamed");
  await expect(fieldsOut.getByRole("row", { name: "entry 2" })).toContainText("→");

  const outgoing = panel.getByTestId("outgoing-fields");
  await expect(outgoing.getByRole("listitem")).toHaveText([/^kdnr/, /^name/, /^ort\s*city of clean-city/, /^hasCity\s*valid of clean-city/, /^country\s*from clean-city/]);
});

test("a name that does not reach the end of the pipeline is reported at its row", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("treeitem", { name: "e2e-broken-city.pipeline.yaml" }).click();
  await expect(page.getByTestId("node-city")).toHaveAttribute("data-severity", "error");
  await page.getByTestId("node-city").click();
  const row = page.getByTestId("properties").getByTestId("list-output").getByRole("row", { name: "entry 2" });
  await expect(row).toContainText('field "valide" does not reach core.to-result of pipeline clean-city (did you mean "valid"?)');
});

// After a run (mockup S56b, states run and inner): the counts of the transforms inside the
// pipeline in the panel, and the pipeline opened with them, its own log lines and "Close run".
test("a mapping shows the counts inside its pipeline and opens it with them", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("treeitem", { name: "e2e-run-city.pipeline.yaml" }).click();
  await expect(page.getByTestId("node-city")).toBeVisible();
  await page.getByRole("button", { name: "Run", exact: true }).click();
  await page.getByRole("dialog", { name: "Run e2e-run-city.pipeline.yaml" }).getByRole("button", { name: "Run" }).click();
  await expect(page.getByTestId("run-status")).toContainText("✔ Last run succeeded", { timeout: 10_000 });

  await page.getByTestId("node-city").click();
  const panel = page.getByTestId("properties");
  await expect(panel.getByTestId("mapping-run")).toContainText("run of clean-city");
  const inside = panel.getByTestId("inside-mapping");
  await expect(inside.getByRole("row")).toHaveText([/^in\s*4$/, /^clean\s*4 → 4$/, /^out\s*4 → 4$/]);
  await inside.getByRole("button", { name: "Open clean-city with these counts" }).click();

  const inner = page.getByRole("tab", { name: /clean-city\.pipeline\.yaml/ });
  await expect(inner).toHaveAttribute("aria-selected", "true");
  const bar = page.getByTestId("mapping-bar");
  await expect(bar).toContainText("of e2e-run-city.pipeline.yaml · mapping city");
  await expect(page.getByTestId("node-in").getByTestId("counts")).toHaveText("4");
  await expect(page.getByTestId("node-clean").getByTestId("counts")).toHaveText("4 → 4");
  await expect(page.getByTestId("node-clean")).toHaveAttribute("data-run", "succeeded");
  await page.getByTestId("node-clean").click();
  await expect(panel.getByTestId("mapping-of")).toHaveText("inside the mapping city of e2e-run-city");
  // The log has only the lines of the pipeline, under the ids of its transforms.
  // (The log is open: a run of the history opens it.)
  const log = page.getByRole("log", { name: "Run log" });
  await expect(log).toContainText('pipeline "clean-city" started');
  await expect(log).not.toContainText("clean-city/");
  await expect(log).not.toContainText("gen");
  await bar.getByRole("button", { name: "Close run" }).click();
  await expect(bar).toHaveCount(0);
  await expect(page.getByTestId("node-clean").getByTestId("counts")).toHaveCount(0);
});

// Opened from a mapping (mockup S56b, state open): the tab says from where, a bar leads back,
// and core.from-result lists the callers with the fields they pass in after their renames.
test("a pipeline opened from a mapping shows its callers and their fields", async ({ page }) => {
  await open(page, "customers-city.pipeline.yaml");
  await page.getByTestId("node-city").getByTestId("open-mapped").click();
  const inner = page.getByRole("tab", { name: /clean-city\.pipeline\.yaml/ });
  await expect(inner).toHaveAttribute("aria-selected", "true");
  await expect(inner).toHaveText(/^clean-city\.pipeline\.yaml\s*↳ city$/);
  const bar = page.getByTestId("origin-bar");
  await expect(bar).toHaveText(/^customers-city\.pipeline\.yaml\s*›\s*city\s*· opened from this mapping/);
  await expect(bar).toContainText("Used by 3 mappings");

  await page.getByTestId("node-in").click();
  const panel = page.getByTestId("properties");
  await expect(panel.getByRole("button", { name: /Callers/ })).toContainText("3 mappings");
  await expect(panel.getByTestId("callers").getByRole("row")).toHaveText([
    /customers-city › city\s*mapping/,
    /e2e-broken-city › city\s*mapping/,
    /e2e-run-city › city\s*mapping/,
  ]);
  // First the fields of the mapping the pipeline was opened from.
  await expect(panel.getByRole("button", { name: /Incoming fields/ })).toContainText("from customers-city › city");
  const fields = panel.getByTestId("caller-fields").getByRole("listitem");
  await expect(fields).toHaveText([/^kdnr\s*int/, /^name\s*string/, /^city\s*ort, renamed\s*string/]);
  await panel.getByRole("combobox", { name: "Fields of the caller" }).click();
  await page.getByRole("option", { name: "e2e-run-city › city" }).click();
  await expect(fields).toHaveText([/^n\s*int/, /^city\s*ort, renamed\s*string/]);

  // Back to the mapping: its pipeline with the mapping selected.
  await bar.getByRole("button", { name: "customers-city.pipeline.yaml" }).click();
  await expect(page.getByRole("tab", { name: /customers-city\.pipeline\.yaml/ })).toHaveAttribute("aria-selected", "true");
  await expectChosen(panel.getByRole("combobox", { name: /^Pipeline/ }), "clean-city");
  // Opened from the explorer, the tab keeps where it came from until it is closed.
  await inner.getByRole("button", { name: "Close clean-city.pipeline.yaml" }).click();
  await page.getByRole("treeitem", { name: "clean-city.pipeline.yaml" }).click();
  await expect(page.getByRole("tab", { name: /clean-city\.pipeline\.yaml/ })).not.toContainText("↳");
  await expect(page.getByTestId("origin-bar")).toHaveCount(0);
});
