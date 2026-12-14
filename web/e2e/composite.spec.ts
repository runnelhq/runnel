import { expect, test, type APIRequestContext } from "@playwright/test";

// Composite actions of the project (ADR 0034, S127b2): a <name>.action.yaml appears in the
// palette as project.<name>, in the group "Project" without a known category, and its
// fields are those of its head. Against the server on a temporary copy of examples/hello.
test.use({ baseURL: "http://127.0.0.1:7398" });
test.describe.configure({ mode: "serial" });

const files: Record<string, string> = {
  "actions/e2e-greet.action.yaml":
    "apiVersion: runnel/v1\nkind: Action\nlabel: E2E Greet\ndescription: Greets someone\nwith:\n  name: { required: true, description: Who is greeted }\n" +
    "actions:\n  - { id: start, type: core.start }\n  - { id: say, type: core.log, with: { message: \"hello {{ with.name }}\" } }\nlinks:\n  - { from: start, to: say }\n",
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
