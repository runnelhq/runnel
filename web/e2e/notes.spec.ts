import type { APIRequestContext, Page } from "@playwright/test";
import { expect, test } from "./copy";
import { clipboardText } from "./editor";

// Notes on the canvas (E41, mockup design/mockups/e41-notes.html): add, edit, move, resize, save, reload, copy and
// delete. Against the server on a temporary copy of examples/hello (e2e/copy.ts, one per worker).

const workflow = "workflows/notes.workflow.yaml";
const pipeline = "pipelines/notes.pipeline.yaml";
const head = `kind: Workflow
apiVersion: runnel/v1
actions:
  - id: start
    type: core.start
  - id: log
    type: core.log
    with:
      message: hello
links:
  - { from: start, to: log }
layout:
  start: { x: 40, y: 240 }
  log: { x: 280, y: 240 }
`;
const text = `${head}notes:
  # who to ask
  - x: 40
    y: 40
    text: |
      ### Orders
      Every **hour**, see [hello](workflows/hello.workflow.yaml).
  - x: 280
    y: 320
    style: warning
    text: Locked at night
`;

const put = (request: APIRequestContext, path: string, data: string) => request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data });
const saved = async (page: Page, path = workflow) => (await page.request.get(`/api/v1/files/${path}`)).text();

test.beforeEach(({ request }) => put(request, workflow, text));
test.afterAll(async ({ request }) => {
  for (const f of [workflow, pipeline]) await request.delete(`/api/v1/files/${f}`, { headers: { "If-Match": "*" } });
});

async function open(page: Page, name = "notes.workflow.yaml") {
  await page.goto("/");
  await page.getByRole("tree").getByText(name, { exact: true }).click();
  await expect(page.getByTestId("canvas").locator(".react-flow__node").first()).toBeVisible();
}
const panel = (page: Page) => page.getByTestId("note-properties");
const save = async (page: Page) => {
  await page.keyboard.press("Control+s");
  await expect(page.getByRole("button", { name: "Save", exact: true })).toBeDisabled();
};

test("shows notes behind the steps, with formatted text and links", async ({ page }) => {
  await open(page);
  const first = page.getByTestId("note-0");
  await expect(first.getByRole("heading", { name: "Orders" })).toBeVisible();
  await expect(first.locator("strong")).toHaveText("hour");
  await expect(page.getByTestId("note-1")).toHaveAttribute("data-look", "warning");
  const z = (id: string) => page.locator(`.react-flow__node[data-id="${id}"]`).evaluate((e) => Number(getComputedStyle(e).zIndex));
  await first.getByRole("heading").click();
  await expect(panel(page)).toBeVisible();
  expect(await z("note:0")).toBeLessThan(await z("log"));
  await first.getByRole("link").click();
  await expect(page.getByRole("tab", { name: /hello\.workflow\.yaml/ })).toHaveAttribute("aria-selected", "true");
});

test("edits, saves and reloads a note", async ({ page }) => {
  await open(page);
  await page.getByTestId("note-1").dblclick();
  const field = panel(page).getByRole("textbox", { name: "Text" });
  await expect(field).toBeFocused();
  await field.fill("Locked **from 2 to 3**");
  // The note is the preview while typing.
  await expect(page.getByTestId("note-1").locator("strong")).toHaveText("from 2 to 3");
  await panel(page).getByRole("button", { name: "Info" }).click();
  await expect(page.getByTestId("note-1")).toHaveAttribute("data-look", "info");
  await panel(page).getByRole("textbox", { name: "Width" }).fill("5");
  await expect(panel(page).getByRole("alert")).toHaveText(/40 to 4000/);
  await panel(page).getByRole("textbox", { name: "Width" }).fill("320");
  await expect.poll(async () => (await page.getByTestId("note-1").evaluate((e: HTMLElement) => e.offsetWidth))).toBe(320);
  await save(page);
  // Only the lines of this note changed.
  expect(await saved(page)).toBe(
    text.replace("    style: warning\n    text: Locked at night\n", '    style: info\n    width: 320\n    text: Locked **from 2 to 3**\n'),
  );
  await page.reload();
  await expect(page.getByTestId("note-1").locator("strong")).toHaveText("from 2 to 3");
});

test("adds a note with N, the button and the menu; left empty it disappears", async ({ page }) => {
  await put(page.request, workflow, head);
  await open(page);
  const field = panel(page).getByRole("textbox", { name: "Text" });
  await page.getByTestId("node-log").click();
  await page.keyboard.press("n");
  await expect(page.getByTestId("note-0")).toBeVisible();
  await expect(field).toBeFocused();
  await expect(field).toHaveValue("");
  await page.getByTestId("node-log").click();
  await expect(page.getByTestId("note-0")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Save", exact: true })).toBeDisabled();

  await page.getByRole("button", { name: "Add note" }).click();
  await expect(field).toBeFocused();
  await page.keyboard.type("First note");
  await page.getByTestId("node-log").click();
  await expect(page.getByTestId("note-0")).toContainText("First note");

  await page.getByTestId("canvas").click({ button: "right", position: { x: 60, y: 60 } });
  await page.getByRole("menuitem", { name: "Add note" }).click();
  await expect(field).toBeFocused();
  await page.keyboard.type("n is typed");
  await save(page);
  const file = await saved(page);
  expect(file.startsWith(`${head}notes:\n`)).toBe(true);
  expect(file.match(/ {4}text: .*/g)).toEqual(["    text: First note", "    text: n is typed"]);

  // Each of them is one step to undo.
  await page.getByTestId("node-log").click();
  await page.keyboard.press("Control+z");
  await expect(page.getByTestId("note-1")).toHaveCount(0);
  await expect(page.getByTestId("note-0")).toBeVisible();
  await page.keyboard.press("Control+y");
  await expect(page.getByTestId("note-1")).toContainText("n is typed");
});

test("a second note does not replace the first one, which is still on its way to the server", async ({ page }) => {
  await put(page.request, workflow, head);
  await open(page);
  const field = panel(page).getByRole("textbox", { name: "Text" });
  let answer = () => {};
  const held = new Promise<void>((resolve) => (answer = resolve));
  await page.route("**/api/v1/workflows/edit", async (route) => {
    await held;
    await route.continue();
  });
  await page.getByRole("button", { name: "Add note" }).click();
  await expect(field).toBeFocused();
  await page.keyboard.type("First note");
  const sent = page.waitForRequest("**/api/v1/workflows/edit");
  await page.getByTestId("node-log").click();
  await sent;
  await page.getByRole("button", { name: "Add note" }).click();
  answer();
  await expect(page.getByTestId("note-1")).toBeVisible();
  await expect(field).toBeFocused();
  await expect(field).toHaveValue("");
  await page.keyboard.type("Second note");
  await save(page);
  expect((await saved(page)).match(/ {4}text: .*/g)).toEqual(["    text: First note", "    text: Second note"]);
});

test("moves and resizes a note", async ({ page }) => {
  await open(page);
  const note = page.getByTestId("note-1");
  await note.click();
  // Distances on the canvas, which may be zoomed out to show all.
  const zoom = parseInt((await page.getByTestId("zoom").textContent())!) / 100;
  const drag = async (x: number, y: number, right: number, down: number) => {
    const [dx, dy] = [right * zoom, down * zoom];
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x + dx / 2, y + dy / 2, { steps: 4 });
    await page.mouse.move(x + dx, y + dy, { steps: 4 });
    await page.mouse.up();
  };
  const handle = async (corner: string) => {
    const b = (await page.locator(`.runnel-note-handle.${corner.replace("-", ".")}`).boundingBox())!;
    return [b.x + b.width / 2, b.y + b.height / 2] as const;
  };
  // To the right: the height still follows the text.
  await drag(...(await handle("bottom-right")), 48, 0);
  await expect.poll(() => note.evaluate((e: HTMLElement) => e.offsetWidth)).toBe(288);
  await expect(panel(page).getByRole("textbox", { name: "Height" })).toHaveValue("");
  await drag(...(await handle("bottom-right")), 0, 80);
  await expect(panel(page).getByRole("textbox", { name: "Height" })).not.toHaveValue("");
  // Clearing the field gives the height back to the text.
  await panel(page).getByRole("textbox", { name: "Height" }).fill("");
  await expect.poll(() => note.evaluate((e: HTMLElement) => e.offsetHeight)).toBeLessThan(60);
  const b = (await note.boundingBox())!;
  await drag(b.x + 60, b.y + 12, 82, 42);
  await expect(page.getByRole("button", { name: "Save", exact: true })).toBeEnabled();
  await save(page);
  // On the grid of 8 px, which can take or add a step; nothing else in the file changed.
  const file = await saved(page);
  const [, x, y] = /- x: (\d+)\n {4}y: (\d+)\n {4}style/.exec(file)!.map(Number);
  expect([x % 8, y % 8]).toEqual([0, 0]);
  expect(Math.abs(x - 360)).toBeLessThanOrEqual(8);
  expect(Math.abs(y - 360)).toBeLessThanOrEqual(8);
  expect(file).toBe(text.replace("  - x: 280\n    y: 320\n    style: warning\n", `  - x: ${x}\n    y: ${y}\n    style: warning\n    width: 288\n`));
});

test("a text longer than its height runs out", async ({ page }) => {
  await put(page.request, workflow, text.replace("    style: warning\n", "    height: 64\n").replace("Locked at night", "Locked at night, ".repeat(20)));
  await open(page);
  await expect(page.getByTestId("note-1").getByText("More in the properties")).toBeVisible();
  await expect(page.getByTestId("note-0").getByText("More in the properties")).toHaveCount(0);
});

test("copies, cuts, pastes and deletes steps and notes together", async ({ page }) => {
  await open(page);
  await page.getByTestId("node-log").click();
  await page.getByTestId("note-1").click({ modifiers: ["ControlOrMeta"] });
  await expect(page.getByText("2 elements selected.")).toBeVisible();
  await page.keyboard.press("Control+c");
  await expect.poll(() => clipboardText(page)).toContain("1 action, 0 links and 1 note");
  await page.keyboard.press("Control+v");
  await expect(page.getByText("Pasted 1 action and 1 note")).toBeVisible();
  await expect(page.getByTestId("note-2")).toContainText("Locked at night");
  await page.keyboard.press("Delete");
  await expect(page.getByText("Deleted log-2 and 1 note")).toBeVisible();
  await expect(page.getByTestId("note-2")).toHaveCount(0);

  // A note alone fits into a pipeline as well.
  await page.getByTestId("note-1").click({ button: "right" });
  await page.getByRole("menuitem", { name: "Cut" }).click();
  await expect(page.getByText("Cut 1 note")).toBeVisible();
  await expect(page.getByTestId("note-1")).toHaveCount(0);
  await expect(page.getByTestId("note-0")).toBeVisible();
  await put(page.request, pipeline, "kind: Pipeline\napiVersion: runnel/v1\ntransforms:\n  - id: a\n    type: core.dummy\nlayout:\n  a: { x: 0, y: 0 }\n");
  await save(page);
  await open(page, "notes.pipeline.yaml");
  await page.getByTestId("node-a").hover();
  await page.keyboard.press("Control+v");
  await expect(page.getByText("Pasted 1 note")).toBeVisible();
  await expect(page.getByTestId("note-0")).toContainText("Locked at night");
  await expect(panel(page)).toBeVisible();
});

test("a building block takes selected notes along", async ({ page }) => {
  await open(page);
  await page.getByTestId("note-1").click();
  await page.getByTestId("node-log").click({ modifiers: ["ControlOrMeta"] });
  await page.getByTestId("node-log").click({ button: "right" });
  await page.getByRole("menuitem", { name: /Save as building block/ }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toContainText("selected action and 1 note into a composite action");
  await expect(dialog).toContainText("text: Locked at night");
});

test("a problem of a note leads to its field, and the YAML view to its lines", async ({ page }) => {
  await put(page.request, workflow, text.replace("style: warning", "style: hint"));
  await open(page);
  await page.getByRole("region", { name: "Problems and log" }).getByRole("button", { name: /^Problems/ }).click();
  await page.getByText('note #2: unknown style "hint" (expected info, warning)').first().click();
  await expect(panel(page).getByRole("alert")).toContainText("unknown style");
  await page.getByRole("button", { name: "YAML", exact: true }).click();
  await expect(page.locator(".cm-activeLine")).toContainText("- x: 280");
});

test("without a layout the steps begin below the notes", async ({ page }) => {
  await put(page.request, workflow, text.replace(/layout:\n.*\n.*\n/, ""));
  await open(page);
  const bottom = await page.getByTestId("note-1").evaluate((e) => e.getBoundingClientRect().bottom);
  const top = await page.getByTestId("node-start").evaluate((e) => e.getBoundingClientRect().top);
  expect(top).toBeGreaterThan(bottom);
});
