import type { APIRequestContext } from "@playwright/test";
import { expect, test } from "./copy";
import { clipboardText, editorText, fillCode } from "./editor";

// Composite actions of the project (ADR 0034, S127b2): a <name>.action.yaml appears in the
// palette as project.<name>, in the group "Project" without a known category, and its
// fields are those of its head. Against the server on a temporary copy of examples/hello.
test.describe.configure({ mode: "serial" });

const files: Record<string, string> = {
  "actions/e2e-greet.action.yaml":
    "apiVersion: runnel/v1\nkind: Action\nlabel: E2E Greet\ndescription: Greets someone\nwith:\n  name: { required: true, description: Who is greeted }\n" +
    "actions:\n  - { id: start, type: core.start }\n  - id: say\n    type: core.log\n    with:\n      message: \"hello {{ with.name }}\"\nlinks:\n  - { from: start, to: say }\n",
  // internal: true – only for composite actions, not in the palette (S136).
  "actions/e2e-helper.action.yaml":
    "apiVersion: runnel/v1\nkind: Action\nlabel: E2E Helper\ninternal: true\nactions:\n  - { id: start, type: core.start }\n",
  "workflows/e2e-composite.workflow.yaml":
    "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: start, type: core.start }\n  - { id: greet, type: project.e2e-greet, with: { name: World } }\nlinks:\n  - { from: start, to: greet }\n",
};

const put = async (request: APIRequestContext, path: string, data: string) =>
  expect((await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data })).ok()).toBe(true);

test.beforeAll(async ({ request }) => {
  for (const [path, data] of Object.entries(files)) await put(request, path, data);
});

test.afterAll(async ({ request }) => {
  for (const path of Object.keys(files)) await request.delete(`/api/v1/files/${path}`, { headers: { "If-Match": "*" } });
  await request.delete("/api/v1/folders/actions");
});

test("a composite action of the project is in the palette and the panel", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("treeitem", { name: "e2e-composite.workflow.yaml" }).click();
  await expect(page.getByTestId("node-greet")).not.toHaveAttribute("data-severity", "error");
  await page.getByLabel("Search actions").fill("e2e greet");
  await expect(page.getByRole("region", { name: "Palette" }).getByRole("group", { name: "Project" })).toContainText("E2E Greet");
  await page.getByLabel("Search actions").fill("e2e");
  await expect(page.getByRole("region", { name: "Palette" })).toContainText("E2E Greet");
  await expect(page.getByRole("region", { name: "Palette" })).not.toContainText("E2E Helper");
  await page.getByTestId("node-greet").click();
  const panel = page.getByRole("region", { name: "Properties" });
  await expect(panel.getByRole("heading", { name: "E2E Greet" })).toBeVisible();
  await expect(panel).toContainText("Who is greeted");
});

// The building block as a step (mockup E44a, states palette and help; E44b2a): source in the
// palette, help with "Open definition", and the definition from the canvas (menu, F12, double-click).
test("a composite action shows its source and opens its definition", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("treeitem", { name: "e2e-composite.workflow.yaml" }).click();
  await expect(page.getByTestId("node-greet")).toBeVisible();
  const tile = page.getByTestId("palette-project.e2e-greet");
  await expect(tile).toContainText("Project");
  await tile.hover();
  await tile.getByRole("button", { name: "Help for project.e2e-greet" }).click();
  const badges = page.getByTestId("help-badges");
  await expect(badges).toContainText("Composite action");
  await expect(badges).toContainText("Project");
  await expect(badges).not.toContainText("Built-in");
  await expect(page.getByTestId("help-panel")).toContainText("Defined in actions/e2e-greet.action.yaml");
  await badges.getByRole("button", { name: "Open definition" }).click();
  const definition = page.getByRole("tab", { name: /e2e-greet\.action\.yaml/ });
  await expect(definition).toHaveAttribute("aria-selected", "true");

  // From the canvas: the context menu of the step …
  const workflow = page.getByRole("tab", { name: /e2e-composite\.workflow\.yaml/ });
  await workflow.click();
  await page.getByTestId("node-greet").click({ button: "right" });
  await page.getByRole("menuitem", { name: /Open definition/ }).click();
  await expect(definition).toHaveAttribute("aria-selected", "true");
  // … F12 on the selected step (the help from the palette closed: the panel shows the step) …
  await workflow.click();
  await page.getByTestId("help-panel").getByRole("button", { name: "Close help" }).click();
  await page.getByTestId("node-greet").click();
  await expect(page.getByTestId("composite-hint")).toContainText("Composite action of this project");
  await page.keyboard.press("F12");
  await expect(definition).toHaveAttribute("aria-selected", "true");
  // … and a double-click on it; a built-in step has no definition.
  await workflow.click();
  await page.getByTestId("node-start").click({ button: "right" });
  await expect(page.getByRole("menuitem", { name: /Open definition/ })).toHaveCount(0);
  await page.keyboard.press("Escape");
  await page.getByTestId("node-greet").dblclick({ position: { x: 12, y: 12 } });
  await expect(definition).toHaveAttribute("aria-selected", "true");
});

// The building block as a file (mockup E44, state "head"; E44b2b1): canvas and YAML, the head
// in the properties panel when nothing is selected, edits through POST /actions/edit.
test("a composite action opens on the canvas with its head in the panel", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("treeitem", { name: "e2e-greet.action.yaml" }).click();
  await expect(page.getByTestId("node-say")).toBeVisible();
  await expect(page.getByTestId("crumbs")).toHaveAttribute("data-kind", "Composite action");
  await expect(page.getByTestId("type-name")).toHaveText("project.e2e-greet");
  // It does not run on its own ("Try…" comes later).
  await expect(page.getByRole("button", { name: "Run", exact: true })).toHaveCount(0);

  const head = page.getByTestId("composite-head");
  await expect(head).toContainText("project.e2e-greet");
  await expect(head.getByLabel("Label")).toHaveValue("E2E Greet");
  await head.getByLabel("Label").fill("E2E Greeting");
  await head.getByLabel("Label").press("Tab");
  await head.getByLabel("Category").selectOption("files");
  // The checkbox follows the file: it is checked once the server has changed the text.
  await head.getByRole("checkbox", { name: /Internal/ }).click();
  await expect(head.getByRole("checkbox", { name: /Internal/ })).toBeChecked();

  // The field under with: opens as a form; a new field gets a type and is required.
  const fields = head.getByRole("list", { name: "Fields under with:" });
  await expect(fields.getByTestId("with-0")).toContainText("name");
  await expect(fields.getByTestId("with-0")).toContainText("string · required");
  await head.getByRole("button", { name: "Add field" }).click();
  const added = fields.getByTestId("with-1");
  await expect(added.getByLabel("Name")).toBeFocused();
  await added.getByLabel("Name").fill("times");
  await added.getByLabel("Name").press("Enter");
  await expect(added).toContainText("times");
  await added.getByLabel("Type").selectOption("integer");
  await added.getByLabel("Default").fill("2");
  await added.getByLabel("Default").press("Tab");
  await expect(added).toContainText("integer · default");

  // An output with an expression as its value.
  await head.getByRole("button", { name: /^Outputs/ }).click();
  await head.getByRole("button", { name: "Add output" }).click();
  await expect(head.getByTestId("outputs-0").getByLabel("Name")).toHaveValue("output_1");

  // A step from the palette goes into the content.
  const target = (await page.getByTestId("node-say").boundingBox())!;
  const canvas = (await page.getByTestId("canvas").boundingBox())!;
  await page.getByTestId("palette-core.wait").dragTo(page.getByTestId("canvas"), {
    targetPosition: { x: target.x - canvas.x + target.width / 2, y: target.y - canvas.y + 200 },
  });
  await page.getByRole("textbox", { name: "Action id" }).press("Enter");
  await expect(page.getByTestId("node-wait-1")).toBeVisible();

  await page.getByRole("button", { name: "YAML", exact: true }).click();
  const text = await editorText(page);
  expect(text).toContain("label: E2E Greeting\n");
  expect(text).toContain("category: files\ninternal: true\n");
  expect(text).toMatch(/ {2}times:\n {4}type: integer\n {4}default: 2\n/);
  expect(text).toContain("outputs:\n  output_1:\n");
  expect(text).toContain("type: core.wait");
});

// Copy, cut and paste (E16) work inside a composite action and between it and a workflow.
test("copies, cuts and pastes actions of a composite action", async ({ page }) => {
  const toast = (text: string) => page.getByRole("status").filter({ hasText: text });
  await page.goto("/");
  await page.getByRole("treeitem", { name: "e2e-greet.action.yaml" }).click();
  await page.getByTestId("node-say").click();
  await page.keyboard.press("ControlOrMeta+c");
  await expect.poll(() => clipboardText(page)).toContain("# Runnel: 1 action and 0 links from actions/e2e-greet.action.yaml");
  await page.keyboard.press("ControlOrMeta+v");
  await expect(toast("Pasted 1 action")).toContainText("renamed say to say-2 · 1 link to other actions left out");
  await expect(page.getByTestId("node-say-2")).toBeVisible();
  await page.getByTestId("node-say-2").click();
  await page.keyboard.press("ControlOrMeta+x");
  await expect(toast("Cut 1 action")).toBeVisible();
  await expect(page.getByTestId("node-say-2")).toHaveCount(0);

  // Into a workflow, and from there back into the composite action.
  await page.getByRole("treeitem", { name: "e2e-composite.workflow.yaml" }).click();
  await expect(page.getByTestId("node-greet")).toBeVisible();
  await page.getByTestId("canvas").hover();
  await page.keyboard.press("ControlOrMeta+v");
  await expect(page.getByTestId("node-say-2")).toBeVisible();
  await page.getByTestId("node-greet").click();
  await page.keyboard.press("ControlOrMeta+c");
  await expect.poll(() => clipboardText(page)).toContain("from workflows/e2e-composite.workflow.yaml");
  await page.getByRole("treeitem", { name: "e2e-greet.action.yaml" }).click();
  await expect(page.getByTestId("node-say")).toBeVisible();
  await page.getByTestId("canvas").hover();
  await page.keyboard.press("ControlOrMeta+v");
  await expect(page.getByTestId("node-greet")).toBeVisible();

  // Transforms do not fit; the message names the kind of file.
  await page.evaluate(() => navigator.clipboard.writeText("transforms:\n  - id: x\n    type: core.dummy\n"));
  await page.keyboard.press("ControlOrMeta+v");
  await expect(toast("Transforms cannot be pasted into a composite action")).toBeVisible();
});

// The palette follows a saved head at once: the category (also one whose name is as long as the
// old one, so that the size of the file stays), the label and "internal".
test("the palette follows the saved head of a composite action", async ({ page, request }) => {
  const path = "actions/e2e-moved.action.yaml";
  await put(request, path, "apiVersion: runnel/v1\nkind: Action\nlabel: E2E Moved\ncategory: general\nactions:\n  - { id: start, type: core.start }\n");
  try {
    await page.goto("/");
    await page.getByRole("treeitem", { name: "e2e-moved.action.yaml" }).click();
    const palette = page.getByRole("region", { name: "Palette" });
    const tile = page.getByTestId("palette-project.e2e-moved");
    const inGroup = (name: string) => palette.getByRole("group", { name, exact: true }).getByTestId("palette-project.e2e-moved");
    await expect(inGroup("General")).toBeVisible();
    const head = page.getByTestId("composite-head");
    const save = async () => {
      const tab = page.getByRole("tab", { name: /e2e-moved\.action\.yaml/ });
      await expect(tab).toHaveAttribute("data-dirty");
      await page.keyboard.press("Control+s");
      await expect(tab).not.toHaveAttribute("data-dirty");
    };
    for (const [value, group] of [["network", "Network"], ["files", "Files"]] as const) {
      await head.getByLabel("Category").selectOption(value);
      await save();
      await expect(inGroup(group)).toBeVisible();
      await expect(tile).toHaveCount(1);
    }
    await head.getByLabel("Label").fill("E2E Renamed");
    await head.getByLabel("Label").press("Tab");
    await save();
    await expect(tile).toContainText("E2E Renamed");
    await head.getByRole("checkbox", { name: /Internal/ }).click();
    await save();
    await expect(tile).toHaveCount(0);
  } finally {
    await request.delete(`/api/v1/files/${path}`, { headers: { "If-Match": "*" } });
  }
});

// New → Building block (E44b2b1): actions/<name>.action.yaml with core.start, the label from the name.
test("creates a building block from the template", async ({ page, request }) => {
  await page.goto("/");
  await page.getByRole("button", { name: "New", exact: true }).click();
  await page.getByRole("menu", { name: "New" }).getByRole("menuitem", { name: /^Building block/ }).click();
  const input = page.getByRole("tree").getByRole("textbox", { name: "Name of the new building block" });
  await expect(input).toHaveValue("new-block");
  await input.fill("e2e-new-block");
  await input.press("Enter");
  await expect(page.getByRole("tab", { name: /e2e-new-block\.action\.yaml/ })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByTestId("node-start")).toBeVisible();
  await expect(page.getByTestId("composite-head").getByLabel("Label")).toHaveValue("E2e New Block");
  await expect(page.getByTestId("error-count")).toHaveCount(0);
  await request.delete("/api/v1/files/actions/e2e-new-block.action.yaml", { headers: { "If-Match": "*" } });
});

// Used by and with.<field> (E44b2b2): the head lists the saved files whose steps call the
// block; expressions inside know the fields under with: instead of params, vars and env.
test("a composite action lists its callers and suggests its fields in expressions", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("treeitem", { name: "e2e-greet.action.yaml" }).click();
  const usedBy = page.getByTestId("used-by");
  await expect(usedBy).toContainText("workflows/e2e-composite.workflow.yaml");
  await expect(usedBy).toContainText("greet");

  await page.getByTestId("node-say").click();
  const message = page.getByRole("region", { name: "Properties" }).locator('[data-field="with.message"]').getByRole("textbox");
  await message.click();
  await page.keyboard.press("End");
  await page.keyboard.type(" {{");
  const suggestions = page.getByRole("listbox");
  await expect(suggestions.getByRole("option", { name: /^C with map/ })).toBeVisible();
  await expect(suggestions.getByRole("option", { name: /params/ })).toHaveCount(0);
  await page.keyboard.type("with.");
  await expect(suggestions.getByRole("option")).toHaveCount(1);
  await expect(suggestions.getByRole("option").first()).toContainText("name");
  await expect(suggestions.getByRole("option").first()).toContainText("string");
  await page.keyboard.press("Escape");
  // Back to the saved text: a half-typed expression would be applied when the field is left (#795).
  await fillCode(message, "hello {{ with.name }}");

  // A click on a caller opens it.
  await page.getByTestId("canvas").click({ position: { x: 12, y: 12 } });
  await usedBy.getByRole("button", { name: "workflows/e2e-composite.workflow.yaml" }).click();
  await expect(page.getByRole("tab", { name: /e2e-composite\.workflow\.yaml/ })).toHaveAttribute("aria-selected", "true");
});
