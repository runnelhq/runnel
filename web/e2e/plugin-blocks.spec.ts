import { expect, test, type APIRequestContext } from "@playwright/test";

// Composite actions of a plugin (S129c, mockup design/mockups/e44-composite.html, state
// plugin): in the palette and the help with the name of the plugin as source; "Open
// definition" opens the file in the folder of the plugin, read only. The plugin has no
// program (ADR 0034). Before the approval, its overview and the dialog "Trust plugin …?"
// show what the composite actions use (S129d, design/mockups/s129d-plugin-uses.html). Against the server on a temporary copy of examples/hello.
test.use({ baseURL: "http://127.0.0.1:7398" });
test.describe.configure({ mode: "serial" });

const files: Record<string, string> = {
  "plugins/graph/graph.plugin.yaml": "kind: Plugin\napiVersion: runnel/v1\nversion: 1.0.0\nnamespace: graph\n",
  "plugins/graph/actions/upload.action.yaml":
    "apiVersion: runnel/v1\nkind: Action\nlabel: E2E Upload\ndescription: Uploads a file\ncategory: network\n" +
    "with:\n  file: { required: true, description: The file to upload }\n" +
    'actions:\n  - { id: start, type: core.start }\n  - { id: say, type: core.log, with: { message: "upload {{ with.file }}" } }\nlinks:\n  - { from: start, to: say }\n',
  "plugins/graph/actions/clean.action.yaml":
    "apiVersion: runnel/v1\nkind: Action\nlabel: E2E Clean\n" +
    'actions:\n  - { id: start, type: core.start }\n  - { id: get, type: http.request, with: { method: GET, url: "https://graph.microsoft.com/v1.0/me" } }\n' +
    "  - { id: del, type: file.delete, with: { path: out/old.csv } }\nlinks:\n  - { from: start, to: get }\n  - { from: get, to: del }\n",
  "workflows/e2e-graph.workflow.yaml":
    "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: start, type: core.start }\n  - { id: up, type: graph.upload, with: { file: a.csv } }\nlinks:\n  - { from: start, to: up }\n",
};

const put = async (request: APIRequestContext, path: string, data: string) =>
  expect((await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data })).ok()).toBe(true);

test.beforeAll(async ({ request }) => {
  for (const [path, data] of Object.entries(files)) await put(request, path, data);
});

test("the overview and the approval show what the composite actions use", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("treeitem", { name: "graph", exact: true }).locator("> div").click();
  const view = page.getByTestId("plugin-view");
  await expect(view).toContainText("Composite actions from YAML, no program of its own");
  await expect(view).toContainText("Its composite actions cannot be used");
  const usage = view.getByRole("region", { name: "What its composite actions use" });
  await expect(usage).toContainText("2 files");
  await expect(usage.getByTestId("composite-usage")).toContainText("core.log");
  // file.delete works with files: marked with "!" and its meaning, not by colour alone.
  await expect(usage.getByTitle("Runs programs or code or works with files")).toHaveText("!file.delete");
  await expect(usage).toContainText("runs programs or code or works with files");
  await expect(usage).toContainText("graph.microsoft.com");
  await expect(view.getByRole("region", { name: "Types" })).toContainText("The composite actions are listed once the plugin is trusted.");
  await expect(view.getByRole("region", { name: "Program" })).toContainText("none – composite actions only");

  await page.getByRole("button", { name: "Trust…", exact: true }).click();
  const dialog = page.getByRole("alertdialog", { name: "Trust plugin graph?" });
  await expect(dialog).toContainText("This plugin has no program; Runnel starts nothing for it.");
  await expect(dialog).toContainText("– none, composite actions only");
  await expect(dialog.getByTestId("trust-usage")).toContainText("2 files, read without starting anything");
  await expect(dialog.getByTestId("trust-usage")).toContainText("!file.delete");
  await dialog.getByRole("button", { name: "Trust plugin" }).click();
  await expect(page.getByTestId("plugin-state")).toHaveText("✓ Trusted");

  // Once trusted: the composite actions with their files; the section stays.
  const types = view.getByRole("region", { name: "Types" });
  await expect(types.getByRole("row", { name: /graph\.upload/ })).toContainText("Composite action");
  await expect(view.getByRole("region", { name: "What its composite actions use" })).toBeVisible();
  await types.getByRole("button", { name: "plugins/graph/actions/upload.action.yaml" }).click();
  await expect(page.getByTestId("read-only")).toBeVisible();
});

test.afterAll(async ({ request }) => {
  await request.post("/api/v1/plugins/graph/untrust", { data: {} });
  for (const path of Object.keys(files)) await request.delete(`/api/v1/files/${path}`, { headers: { "If-Match": "*" } });
  await request.delete("/api/v1/folders/plugins/graph/actions");
  await request.delete("/api/v1/folders/plugins/graph");
  await request.delete("/api/v1/folders/plugins");
});

test("a composite action of a plugin shows its plugin and opens read only", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("treeitem", { name: "e2e-graph.workflow.yaml" }).click();
  await expect(page.getByTestId("node-up")).not.toHaveAttribute("data-severity", "error");

  // Palette and help: the plugin as source, the definition in its folder.
  const tile = page.getByTestId("palette-graph.upload");
  await expect(tile).toContainText("graph");
  await tile.hover();
  await tile.getByRole("button", { name: "Help for graph.upload" }).click();
  const badges = page.getByTestId("help-badges");
  await expect(badges).toContainText("Composite action");
  await expect(badges).toContainText("graph");
  await expect(page.getByTestId("help-panel")).toContainText("Defined in plugins/graph/actions/upload.action.yaml");
  await badges.getByRole("button", { name: "Open definition" }).click();
  const definition = page.getByRole("tab", { name: /upload\.action\.yaml/ });
  await expect(definition).toHaveAttribute("aria-selected", "true");

  // The file: read only, with its type, the notice and the head without changes.
  await expect(page.getByTestId("node-say")).toBeVisible();
  await expect(page.getByTestId("type-name")).toHaveText("graph.upload");
  await expect(page.getByTestId("read-only")).toBeVisible();
  await expect(page.getByTestId("plugin-block-notice")).toContainText("From plugin graph 1.0.0 – read only");
  await expect(page.getByRole("button", { name: /^Save/ })).toHaveCount(0);
  const head = page.getByTestId("composite-head");
  await expect(head).toContainText("graph.upload");
  await expect(head.getByLabel("Label")).toHaveValue("E2E Upload");
  await expect(head.getByLabel("Label")).toBeDisabled();
  await expect(head.getByLabel("Category")).toBeDisabled();
  await expect(head.getByRole("checkbox", { name: /Internal/ })).toBeDisabled();
  await expect(head.getByRole("button", { name: "+ Add field" })).toHaveCount(0);
  // An entry opens to be read; its fields are disabled, it cannot be moved or deleted.
  const fields = head.getByRole("list", { name: "Fields under with:" });
  await fields.getByTestId("with-0").getByRole("button", { expanded: false }).click();
  await expect(fields.getByTestId("with-0").getByLabel("Description")).toBeDisabled();
  await expect(fields.getByRole("button", { name: /Delete field/ })).toHaveCount(0);
  await expect(head.getByTestId("used-by")).toContainText("workflows/e2e-graph.workflow.yaml");

  // A step of the content: its fields are disabled too; the canvas does not delete it.
  await page.getByTestId("node-say").click();
  await expect(page.getByRole("region", { name: "Properties" }).getByLabel("Message")).toHaveAttribute("contenteditable", "false");
  await page.keyboard.press("Delete");
  await expect(page.getByTestId("node-say")).toBeVisible();

  // The YAML view shows the text without an editor.
  await page.getByRole("button", { name: "YAML", exact: true }).click();
  await expect(page.locator(".cm-content")).toHaveCount(0);
  await expect(page.getByText("upload {{ with.file }}")).toBeVisible();

  // "Open plugin" opens its overview.
  await page.getByTestId("plugin-block-notice").getByRole("button", { name: "Open plugin" }).click();
  await expect(page.getByRole("tab", { name: /graph\.plugin\.yaml/ })).toHaveAttribute("aria-selected", "true");
});
