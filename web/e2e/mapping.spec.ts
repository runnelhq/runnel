import { readFileSync } from "node:fs";
import type { APIRequestContext, Page } from "@playwright/test";
import { expect, test } from "./copy";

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
  await expect(panel.getByRole("combobox", { name: /^Pipeline/ })).toHaveValue("clean-city");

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
