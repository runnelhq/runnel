import { expect, test } from "./copy";

// The keys of menus, tree and dialogs (mockup design/mockups/e54-consistency-2.html). Against the
// server on a temporary copy of examples/hello (e2e/copy.ts, one per worker).

const path = "workflows/keys.workflow.yaml";
const workflow = `kind: Workflow
apiVersion: runnel/v1
description: keys
actions:
  - id: start
    type: core.start
  - id: first
    type: core.log
    with:
      message: hello
links:
  - { from: start, to: first }
`;

test.beforeEach(async ({ request }) => {
  await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data: workflow });
});
test.afterEach(async ({ request }) => {
  await request.delete(`/api/v1/files/${path}`, { headers: { "If-Match": "*" } });
  await request.delete("/api/v1/files/actions/keys-block.action.yaml", { headers: { "If-Match": "*" } });
});

test("Tab stops once at the tree, the arrow keys go through it", async ({ page }) => {
  await page.goto("/");
  const tree = page.getByRole("tree", { name: "Project files" });
  await expect(tree.locator('[data-row][tabindex="0"]')).toHaveCount(1);
  const row = (p: string) => tree.locator(`[data-row="${p}"]`);
  await expect(row(path)).toBeVisible();
  await tree.locator('[data-row][tabindex="0"]').focus();
  await page.keyboard.press("Home");
  const first = await tree.locator("[data-row]").first().getAttribute("data-row");
  await expect(row(first!)).toBeFocused();
  await page.keyboard.press("End");
  await expect(tree.locator("[data-row]").last()).toBeFocused();

  // Left goes to the folder, closes it; right opens it and enters it.
  await row(path).focus();
  await page.keyboard.press("ArrowLeft");
  await expect(row("workflows")).toBeFocused();
  await page.keyboard.press("ArrowLeft");
  await expect(row(path)).toHaveCount(0);
  await page.keyboard.press("ArrowRight");
  await expect(row(path)).toBeVisible();
  await page.keyboard.press("ArrowRight");
  await expect(row("workflows")).not.toBeFocused();
  await expect(tree.locator('[data-row][tabindex="0"]')).toHaveCount(1);
  await expect(tree.locator('[data-row][tabindex="0"]')).toBeFocused();
});

test("a menu goes round with the arrow keys and gives the focus back", async ({ page }) => {
  await page.goto("/");
  const create = page.getByRole("button", { name: "New", exact: true });
  await create.focus();
  await page.keyboard.press("Enter");
  const items = page.getByRole("menu", { name: "New" }).locator('[role="menuitem"]:not([disabled])');
  await expect(items.first()).toBeFocused();
  await page.keyboard.press("ArrowUp");
  await expect(items.last()).toBeFocused();
  await page.keyboard.press("ArrowDown");
  await expect(items.first()).toBeFocused();
  await page.keyboard.press("End");
  await expect(items.last()).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(items).toHaveCount(0);
  await expect(create).toBeFocused();
});

test("Tab stays in a dialog, Enter in a field saves", async ({ page, request }) => {
  await page.goto("/");
  await page.getByRole("tree").getByText("keys.workflow.yaml", { exact: true }).click();
  await page.getByTestId("node-first").click();
  await page.getByTestId("node-first").click({ button: "right" });
  await page.getByRole("menuitem", { name: /Save as building block/ }).click();
  const dialog = page.getByRole("dialog", { name: "Save as building block" });
  await expect(dialog.getByRole("button", { name: "Save" })).toBeEnabled();
  const inside = () => dialog.evaluate((d) => d.contains(document.activeElement));
  for (const key of ["Tab", "Shift+Tab"]) {
    for (let i = 0; i < 25; i++) {
      await page.keyboard.press(key);
      expect(await inside()).toBe(true);
    }
  }
  const name = dialog.getByLabel("Name", { exact: true });
  await name.fill("keys-block");
  await expect(dialog.getByRole("button", { name: "Save" })).toBeEnabled();
  await name.press("Enter");
  await expect(dialog).toBeHidden();
  expect((await request.get("/api/v1/files/actions/keys-block.action.yaml")).status()).toBe(200);
});

test("the focus ring is the same for buttons and rows, with the keyboard only", async ({ page }) => {
  await page.goto("/");
  const create = page.getByRole("button", { name: "New", exact: true });
  await expect(create).toBeVisible();
  await page.keyboard.press("Tab");
  const ring = await page.evaluate(() => {
    const s = getComputedStyle(document.activeElement!);
    return `${s.outlineStyle} ${s.outlineWidth}`;
  });
  expect(ring).toBe("solid 2px");
  await create.click();
  await page.keyboard.press("Escape");
});
