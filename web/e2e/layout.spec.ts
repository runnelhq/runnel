import { expect, test, type Locator, type Page } from "@playwright/test";

// Resizing the panels of the editor (E27, mockup design/mockups/e27-resize.html): the sidebar,
// the properties panel and the panel below the canvas, with the mouse and the keyboard, their
// limits, the defaults on a double-click, the sizes remembered in the browser and the order in
// which the panels give way in a small window. The data split is tested in data.spec.ts.

const sidebar = (page: Page) => page.locator("aside");
const properties = (page: Page) => page.getByRole("region", { name: "Properties" });
const body = (page: Page) => page.getByTestId("bottom-body");
const handle = (page: Page, name: string) => page.getByRole("separator", { name });
const width = async (l: Locator) => Math.round((await l.boundingBox())!.width);

async function open(page: Page) {
  await page.goto("/");
  await page.getByRole("tree").getByText("hello.workflow.yaml", { exact: true }).click();
  await expect(page.getByTestId("node-start")).toBeVisible();
  await expect(properties(page)).toBeVisible();
}

/**
 * Drags the middle of a handle by dx, dy; the mouse stays in the window, since Firefox reports
 * no movement outside of it to the page in the tests.
 */
async function drag(page: Page, l: Locator, dx: number, dy: number) {
  const box = (await l.boundingBox())!;
  const x = box.x + box.width / 2;
  const y = box.y + Math.min(box.height / 2, 200);
  const { width, height } = page.viewportSize()!;
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(Math.max(0, Math.min(x + dx, width - 1)), Math.max(0, Math.min(y + dy, height - 1)), { steps: 5 });
  await page.mouse.up();
}

test("the sidebar can be resized within its limits and is remembered", async ({ page }) => {
  await open(page);
  const h = handle(page, "Resize sidebar");
  await expect(h).toHaveAttribute("data-tip", "Drag to resize · double-click: default");
  await expect(h).toHaveAttribute("aria-orientation", "vertical");
  await expect(h).toHaveAttribute("aria-valuemin", "200");
  await expect(h).toHaveAttribute("aria-valuemax", "480");
  await expect.poll(() => width(sidebar(page))).toBe(280);

  await drag(page, h, 100, 0);
  await expect.poll(() => width(sidebar(page))).toBe(380);
  await expect(h).toHaveAttribute("aria-valuenow", "380");
  // At the limit the edge stays while the mouse goes on.
  await drag(page, h, 400, 0);
  await expect.poll(() => width(sidebar(page))).toBe(480);
  await drag(page, h, -600, 0);
  await expect.poll(() => width(sidebar(page))).toBe(200);

  // Keyboard: → makes it wider, Shift 64 px, Home and End go to the limits.
  await h.focus();
  await page.keyboard.press("ArrowRight");
  await expect.poll(() => width(sidebar(page))).toBe(216);
  await page.keyboard.press("Shift+ArrowRight");
  await expect.poll(() => width(sidebar(page))).toBe(280);
  await page.keyboard.press("ArrowLeft");
  await expect.poll(() => width(sidebar(page))).toBe(264);
  await page.keyboard.press("End");
  await expect.poll(() => width(sidebar(page))).toBe(480);
  await page.keyboard.press("Home");
  await expect.poll(() => width(sidebar(page))).toBe(200);
  await page.keyboard.press("Shift+ArrowRight");

  await page.reload();
  await expect(page.getByRole("tree")).toBeVisible();
  await expect.poll(() => width(sidebar(page))).toBe(264);
  expect(await page.evaluate(() => localStorage.getItem("runnel.layout.sidebarWidth"))).toBe("264");

  await h.dblclick();
  await expect.poll(() => width(sidebar(page))).toBe(280);
  expect(await page.evaluate(() => localStorage.getItem("runnel.layout.sidebarWidth"))).toBeNull();
});

test("the properties panel can be resized up to half the window", async ({ page }) => {
  await open(page);
  const h = handle(page, "Resize properties");
  await expect.poll(() => width(properties(page))).toBe(320);
  await expect(h).toHaveAttribute("aria-valuemin", "280");
  await expect(h).toHaveAttribute("aria-valuemax", "720");

  // Dragging to the left makes the panel wider.
  await drag(page, h, -100, 0);
  await expect.poll(() => width(properties(page))).toBe(420);
  await drag(page, h, -800, 0);
  await expect.poll(() => width(properties(page))).toBe(720);
  await drag(page, h, 800, 0);
  await expect.poll(() => width(properties(page))).toBe(280);

  await h.focus();
  await page.keyboard.press("ArrowLeft");
  await expect.poll(() => width(properties(page))).toBe(296);
  await page.keyboard.press("Shift+ArrowLeft");
  await expect.poll(() => width(properties(page))).toBe(360);
  await page.keyboard.press("ArrowRight");
  await expect.poll(() => width(properties(page))).toBe(344);

  await open(page);
  await expect.poll(() => width(properties(page))).toBe(344);
  await handle(page, "Resize properties").dblclick();
  await expect.poll(() => width(properties(page))).toBe(320);
  expect(await page.evaluate(() => localStorage.getItem("runnel.layout.propertiesWidth"))).toBeNull();
});

test("the panel below the canvas has a height per tab", async ({ page }) => {
  await open(page);
  // No handle while all tabs are closed.
  await expect(handle(page, "Resize bottom panel")).toHaveCount(0);
  await page.getByRole("button", { name: "Problems", exact: true }).click();
  const h = handle(page, "Resize bottom panel");
  await expect(body(page)).toHaveJSProperty("offsetHeight", 168);
  await expect(h).toHaveAttribute("aria-orientation", "horizontal");
  await expect(h).toHaveAttribute("aria-valuemin", "120");

  // Dragging up makes it higher.
  await drag(page, h, 0, -100);
  await expect(body(page)).toHaveJSProperty("offsetHeight", 268);
  // The log keeps its own height.
  await page.getByRole("button", { name: "Log", exact: true }).click();
  await expect(body(page)).toHaveJSProperty("offsetHeight", 198);
  await page.getByRole("button", { name: "Problems", exact: true }).click();
  await expect(body(page)).toHaveJSProperty("offsetHeight", 268);

  // Keyboard: ↑ makes it higher; Home and End go to the limits (End: 70 % of the room below the file bar).
  await h.focus();
  await page.keyboard.press("ArrowUp");
  await expect(body(page)).toHaveJSProperty("offsetHeight", 284);
  await page.keyboard.press("Home");
  await expect(body(page)).toHaveJSProperty("offsetHeight", 120);
  await page.keyboard.press("End");
  const room = await page.getByRole("region", { name: "Problems and log" }).evaluate((el) => el.parentElement!.clientHeight);
  await expect(body(page)).toHaveJSProperty("offsetHeight", Math.round(room * 0.7));
  await expect(h).toHaveAttribute("aria-valuemax", String(Math.round(room * 0.7)));
  await drag(page, h, 0, -400);
  await expect(body(page)).toHaveJSProperty("offsetHeight", Math.round(room * 0.7));
  await page.keyboard.press("Home");
  await page.keyboard.press("Shift+ArrowUp");

  await open(page);
  await page.getByRole("button", { name: "Problems", exact: true }).click();
  await expect(body(page)).toHaveJSProperty("offsetHeight", 184);
  expect(await page.evaluate(() => localStorage.getItem("runnel.layout.bottomHeight.problems"))).toBe("184");
  await handle(page, "Resize bottom panel").dblclick();
  await expect(body(page)).toHaveJSProperty("offsetHeight", 168);
});

test("in a small window the properties give way first, then the sidebar", async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem("runnel.layout.sidebarWidth", "480");
    localStorage.setItem("runnel.layout.propertiesWidth", "600");
  });
  await open(page);
  await expect.poll(() => width(sidebar(page))).toBe(480);
  await expect.poll(() => width(properties(page))).toBe(600);

  // 1200 px: room for 480 + 360 (canvas) + 360, the properties shrink.
  await page.setViewportSize({ width: 1200, height: 800 });
  await expect.poll(() => width(properties(page))).toBe(360);
  await expect.poll(() => width(sidebar(page))).toBe(480);
  // 1000 px: the properties are at their smallest, the sidebar gives way; the canvas keeps 360 px.
  await page.setViewportSize({ width: 1000, height: 800 });
  await expect.poll(() => width(sidebar(page))).toBe(360);
  await expect.poll(() => width(properties(page))).toBe(280);
  expect(await width(page.getByTestId("canvas"))).toBeGreaterThanOrEqual(360);

  // The remembered widths come back when the window grows.
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect.poll(() => width(sidebar(page))).toBe(480);
  await expect.poll(() => width(properties(page))).toBe(600);
  expect(await page.evaluate(() => localStorage.getItem("runnel.layout.propertiesWidth"))).toBe("600");
});
