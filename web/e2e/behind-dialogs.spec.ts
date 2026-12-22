import type { Locator, Page } from "@playwright/test";
import { expect, test } from "./copy";

// Keys and runs that went wrong in the background: keys of a dialog that reached the canvas,
// the focus after renaming, menus outside the window, runs that stayed "Running". Against the
// server on a temporary copy of examples/hello (e2e/copy.ts, one per worker).

const path = "workflows/behind.workflow.yaml";
const workflow = `kind: Workflow
apiVersion: runnel/v1
actions:
  - id: start
    type: core.start
  - id: first
    type: core.log
    with:
      message: "{{ 1 + 1 }}"
  - id: pause
    type: core.wait
    with:
      duration: 1500ms
links:
  - { from: start, to: first }
  - { from: first, to: pause }
`;

test.beforeEach(async ({ request }) => {
  await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data: workflow });
});
test.afterEach(async ({ request }) => {
  for (const p of [path, "workflows/renamed.workflow.yaml", "workflows/behind2.workflow.yaml"]) {
    await request.delete(`/api/v1/files/${p}`, { headers: { "If-Match": "*" } });
  }
});

async function open(page: Page) {
  // examples/hello has two environments: without remembered values the first run asks.
  await page.addInitScript((p) => localStorage.setItem(`runnel.run:${p}`, JSON.stringify({ environment: "", params: {} })), path);
  await page.goto("/");
  await page.getByRole("tree").getByText("behind.workflow.yaml", { exact: true }).click();
  await expect(page.getByTestId("node-first")).toBeVisible();
}

/** The runs of the test workflow the server knows. */
async function runs(page: Page): Promise<number> {
  const body = (await (await page.request.get(`/api/v1/runs?path=${encodeURIComponent(path)}`)).json()) as { runs: unknown[] };
  return body.runs.length;
}

test("Delete, Ctrl+V and F5 in a dialog do not reach the canvas behind it", async ({ page }) => {
  await open(page);
  const before = await runs(page);
  await page.getByTestId("node-first").click();
  await page.keyboard.press("F1"); // the canvas has the keys
  await page.getByTestId("node-first").click({ button: "right" });
  await page.getByRole("menuitem", { name: /Save as building block/ }).click();
  const dialog = page.getByRole("dialog", { name: "Save as building block" });
  await dialog.getByRole("button", { name: "Cancel" }).focus();
  for (const key of ["Delete", "Backspace", "ControlOrMeta+v", "ControlOrMeta+z", "F5"]) await page.keyboard.press(key);
  await expect(dialog).toBeVisible();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(page.locator('[data-testid^="node-"]')).toHaveCount(3);
  await expect(page.getByTestId("unsaved")).toHaveCount(0);
  expect(await runs(page)).toBe(before);
  // Without a dialog, Delete works as before.
  await page.getByTestId("node-first").click();
  await page.keyboard.press("Delete");
  await expect(page.getByTestId("node-first")).toHaveCount(0);
});

test("Tab stays in the expression editor", async ({ page }) => {
  await open(page);
  await page.getByTestId("node-first").click();
  await page.getByRole("button", { name: "Open the larger editor" }).click();
  const dialog = page.locator('[aria-modal="true"]');
  await expect(dialog).toBeVisible();
  await dialog.getByRole("button", { name: "Cancel" }).focus();
  for (let i = 0; i < 4; i++) {
    await page.keyboard.press("Tab");
    expect(await dialog.evaluate((d) => d.contains(document.activeElement))).toBe(true);
  }
});

test("the row keeps the focus after renaming, Enter on ⋯ opens the menu", async ({ page }) => {
  await page.goto("/");
  const row = (name: string) => page.locator(`[data-row="workflows/${name}.workflow.yaml"]`);
  await row("behind").focus();
  await page.keyboard.press("F2");
  await expect(page.getByRole("textbox", { name: /New name of/ })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(row("behind")).toBeFocused();
  await page.keyboard.press("F2");
  await page.keyboard.type("renamed");
  await page.keyboard.press("Enter");
  await expect(row("renamed")).toBeFocused();
  await expect(row("behind")).toHaveCount(0);
  await row("renamed").hover();
  await row("renamed").getByRole("button", { name: /Actions for/ }).focus();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("menu", { name: "Actions for renamed.workflow.yaml" })).toBeVisible();
  await expect(page.getByTestId("node-first")).toHaveCount(0); // the file did not open
});

test("menus stay inside the window and the canvas", async ({ page }) => {
  await page.setViewportSize({ width: 1100, height: 440 });
  await open(page);
  /** The menu is within the area, a few pixels from its edge. */
  const inside = async (menu: Locator, area: { x: number; y: number; width: number; height: number }) => {
    await expect(menu).toBeVisible();
    const box = (await menu.boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(area.x);
    expect(box.y).toBeGreaterThanOrEqual(area.y);
    expect(box.x + box.width).toBeLessThanOrEqual(area.x + area.width);
    expect(box.y + box.height).toBeLessThanOrEqual(area.y + area.height);
  };
  const row = page.locator('[data-row="workflows/behind.workflow.yaml"]');
  await row.scrollIntoViewIfNeeded();
  const at = (await row.boundingBox())!;
  await row.dispatchEvent("contextmenu", { clientX: at.x + 40, clientY: 420, bubbles: true, cancelable: true });
  await inside(page.getByRole("menu", { name: /Actions for/ }), { x: 0, y: 0, width: 1100, height: 440 });
  await page.keyboard.press("Escape");
  await page.getByTestId("node-pause").click({ button: "right" });
  await inside(page.getByRole("menu", { name: "1 action" }), (await page.locator(".runnel-canvas").boundingBox())!);
  // The last entry can be reached, and the canvas does not cover it.
  await page.keyboard.press("End");
  await expect(page.getByRole("menuitem", { name: /Delete/ })).toBeFocused();
  await expect(page.getByRole("menuitem", { name: /Delete/ })).toBeInViewport({ ratio: 1 });
});

test("a run whose events were lost does not stay Running", async ({ page }) => {
  await open(page);
  // As after a restart of the server: it does not know the last event and answers with reset.
  await page.route("**/api/v1/events?run=*", (route) =>
    route.fulfill({ contentType: "text/event-stream", body: "retry: 500\n\nevent: reset\ndata: {}\n\n" }),
  );
  await page.keyboard.press("F5");
  await expect(page.getByTestId("run-status")).toContainText("Running");
  await expect(page.getByTestId("run-status")).toContainText("Last run succeeded", { timeout: 15_000 });
  await expect(page.getByTestId("node-pause")).toHaveAttribute("data-run", "succeeded");
});

test("only the active tab keeps a stream for its run, which goes on when it is shown again", async ({ page, request }) => {
  await request.put("/api/v1/files/workflows/behind2.workflow.yaml", { headers: { "If-Match": "*" }, data: workflow });
  const streams: string[] = [];
  page.on("request", (r) => r.url().includes("/events?run=") && streams.push(new URL(r.url()).search));
  await open(page);
  await page.keyboard.press("F5");
  await expect(page.getByTestId("node-pause")).toHaveAttribute("data-run", "running");
  await page.getByRole("tree").getByText("behind2.workflow.yaml", { exact: true }).click();
  await page.waitForTimeout(2000); // the run ends while its tab is hidden
  await page.getByRole("tree").getByText("behind.workflow.yaml", { exact: true }).click();
  await expect(page.getByTestId("run-status").filter({ visible: true })).toContainText("Last run succeeded");
  expect(streams).toHaveLength(2);
  expect(streams[1]).not.toContain("since=0");
});

test("holding or repeating F5 starts one run", async ({ page }) => {
  await open(page);
  const before = await runs(page);
  await page.evaluate(() => {
    for (let i = 0; i < 5; i++) document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "F5", code: "F5", bubbles: true, cancelable: true, repeat: i > 2 }));
  });
  await expect(page.getByTestId("run-status")).toContainText("Last run succeeded", { timeout: 10_000 });
  expect(await runs(page)).toBe(before + 1);
});
