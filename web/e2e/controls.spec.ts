import type { Page } from "@playwright/test";
import { expect, test } from "./copy";

// The controls of the editor (mockup design/mockups/e55-controls.html): the select and the
// tooltip with the keyboard, in the run dialog and the file bar of a copy of examples/hello.
test.describe.configure({ mode: "serial" });

const path = "workflows/controls.workflow.yaml";
const text = `kind: Workflow
apiVersion: runnel/v1
parameters:
  - { name: MODE, enum: [fast, slow, safe], default: slow }
  - { name: CITY, enum: [Aachen, Berlin, Bonn, Bremen, Dresden, Essen, Hamburg, Kiel, Ulm], default: Bonn }
actions:
  - { id: start, type: core.start }
`;

test.beforeEach(async ({ request }) => {
  await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data: text });
});
test.afterEach(async ({ request }) => {
  await request.delete(`/api/v1/files/${path}`, { headers: { "If-Match": "*" } });
});

const dialog = (page: Page) => page.getByRole("dialog", { name: "Run controls.workflow.yaml" });
async function openDialog(page: Page) {
  await page.goto("/");
  await page.getByRole("tree").getByText("controls.workflow.yaml", { exact: true }).click();
  await page.getByRole("button", { name: "Run with other values" }).click();
  await expect(dialog(page)).toBeVisible();
}

test("a select is used with the keyboard only", async ({ page }) => {
  await openDialog(page);
  const mode = dialog(page).getByRole("combobox", { name: "MODE" });
  const list = page.getByRole("listbox", { name: "MODE" });
  await expect(mode).toHaveText("slow (default)");
  await mode.focus();

  // The arrows choose, Enter takes.
  await page.keyboard.press("ArrowDown");
  await expect(mode).toHaveAttribute("aria-expanded", "true");
  await expect(list.getByRole("option")).toHaveText(["slow (default)", "fast", "slow", "safe"]);
  await page.keyboard.press("ArrowDown");
  await expect(list.locator('[data-active="true"]')).toHaveText("fast");
  await expect(mode).toHaveAttribute("aria-activedescendant", (await list.getByRole("option", { name: "fast" }).getAttribute("id"))!);
  await page.keyboard.press("Enter");
  await expect(list).toHaveCount(0);
  await expect(mode).toHaveText("fast");
  await expect(mode).toBeFocused();

  // Esc keeps the old value and closes the list only, not the dialog.
  await page.keyboard.press("Enter");
  await page.keyboard.press("End");
  await expect(list.locator('[data-active="true"]')).toHaveText("safe");
  await page.keyboard.press("Escape");
  await expect(list).toHaveCount(0);
  await expect(dialog(page)).toBeVisible();
  await expect(mode).toHaveText("fast");

  // Typing goes to the entry, Tab takes it and goes on.
  await page.keyboard.type("sa");
  await expect(list.locator('[data-active="true"]')).toHaveText("safe");
  await page.keyboard.press("Tab");
  await expect(mode).toHaveText("safe");
  await expect(dialog(page).getByRole("combobox", { name: "CITY" })).toBeFocused();
});

test("a long list has a search", async ({ page }) => {
  await openDialog(page);
  const city = dialog(page).getByRole("combobox", { name: "CITY" });
  const list = page.getByRole("listbox", { name: "CITY" });
  await city.click();
  const search = page.getByRole("combobox", { name: "Search" });
  await expect(search).toBeFocused();
  await search.fill("b");
  await expect(list.getByRole("option")).toHaveText(["Bonn (default)", "Berlin", "Bonn", "Bremen", "Hamburg"]);
  await search.fill("xyz");
  await expect(page.getByText("Nothing found")).toBeVisible();
  await page.keyboard.press("Enter"); // takes nothing
  await search.fill("ham");
  await page.keyboard.press("Enter");
  await expect(list).toHaveCount(0);
  await expect(city).toHaveText("Hamburg");
  await expect(city).toBeFocused();

  // The first letter in the closed field is the start of the search; a click beside closes.
  await page.keyboard.press("k");
  await expect(search).toHaveValue("k");
  await expect(list.locator('[data-active="true"]')).toHaveText("Kiel");
  await dialog(page).getByRole("heading", { name: "Parameters" }).click();
  await expect(list).toHaveCount(0);
  await expect(city).toHaveText("Hamburg");
  await expect(dialog(page)).toBeVisible();
});

test("the list stays in the window and is not cut off", async ({ page }) => {
  await page.setViewportSize({ width: 900, height: 420 });
  await openDialog(page);
  await dialog(page).getByRole("combobox", { name: "CITY" }).click();
  const popup = page.locator("[popover]", { has: page.getByRole("listbox", { name: "CITY" }) });
  const box = (await popup.boundingBox())!;
  expect(box.y).toBeGreaterThanOrEqual(0);
  expect(box.y + box.height).toBeLessThanOrEqual(420);
  // Above the field and shorter through the search, it stays at the field, also if the dialog has moved since.
  await dialog(page).evaluate((d) => (d.style.translate = "0 -3px"));
  await page.getByRole("combobox", { name: "Search" }).fill("ulm");
  const field = (await dialog(page).getByRole("combobox", { name: "CITY" }).boundingBox())!;
  const short = (await popup.boundingBox())!;
  expect(short.height).toBeLessThan(box.height);
  expect(box.y < field.y ? field.y - short.y - short.height : short.y - field.y - field.height).toBeCloseTo(4, 0);
  await page.getByRole("option", { name: "Ulm" }).click();
  await expect(dialog(page).getByRole("combobox", { name: "CITY" })).toHaveText("Ulm");
});

test("tooltips come with the pointer and with the focus", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("tree").getByText("controls.workflow.yaml", { exact: true }).click();
  const tooltip = page.getByRole("tooltip");
  const more = page.getByRole("button", { name: "Run with other values" });
  const copy = page.getByRole("button", { name: "Copy path" });
  await expect(more).not.toHaveAttribute("aria-disabled");

  await copy.hover();
  await expect(tooltip).toHaveText("Copy the file path");
  await expect(copy).toHaveAccessibleDescription("Copy the file path");
  await more.hover(); // the next one at once
  await expect(tooltip).toHaveText("Run with other values…Shift+F5");
  await page.keyboard.press("Escape");
  await expect(tooltip).toHaveCount(0);
  await expect(more).not.toHaveAttribute("aria-describedby");

  await page.mouse.move(400, 400);
  await page.getByRole("button", { name: "Run", exact: true }).focus();
  await page.keyboard.press("Tab");
  await expect(more).toBeFocused();
  await expect(tooltip).toHaveText("Run with other values…Shift+F5");
  await page.keyboard.press("Tab");
  await expect(tooltip.filter({ hasText: "Run with other values" })).toHaveCount(0);
});

test("the tooltip of a row comes only with the pointer, that of a tall line at the pointer", async ({ page }) => {
  await page.goto("/");
  const tooltip = page.getByRole("tooltip");
  const row = page.getByRole("treeitem", { name: "controls.workflow.yaml" });
  await row.getByText("controls.workflow.yaml", { exact: true }).hover();
  await expect(tooltip).toHaveText("workflows/controls.workflow.yaml");
  // The arrow keys move through the rows; the tooltip would cover the next one.
  await row.getByText("controls.workflow.yaml", { exact: true }).click();
  await page.mouse.move(700, 400);
  await page.keyboard.press("ArrowUp");
  await page.keyboard.press("ArrowDown");
  await page.waitForTimeout(700);
  await expect(tooltip).toHaveCount(0);

  const line = page.getByRole("separator", { name: "Resize sidebar" });
  const box = (await line.boundingBox())!;
  await page.mouse.move(box.x + box.width / 2, 300);
  await expect(tooltip).toHaveText("Drag to resize · double-click: default");
  const at = (await tooltip.boundingBox())!;
  expect(at.y).toBeGreaterThan(300);
  expect(at.y).toBeLessThan(340);
});
