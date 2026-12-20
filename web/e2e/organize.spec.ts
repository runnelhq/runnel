import type { Page } from "@playwright/test";
import { expect, test } from "./copy";
import { editorText } from "./editor";

// Organizing the project (mockup design/mockups/e12-organize.html): moving files with
// "Move to…" and by dragging, renaming with an offer to update the references of other
// files by name (ADR 0032), building blocks in any folder. Against the server on a
// temporary copy of examples/hello (e2e/copy.ts, one per worker).
test.describe.configure({ mode: "serial" });

const dir = "zz-organize";
const files: Record<string, string> = {
  [`${dir}/organize-count.pipeline.yaml`]: "kind: Pipeline\napiVersion: runnel/v1\ntransforms:\n  - { id: rows, type: core.generate-rows, with: { count: 3 } }\n",
  [`${dir}/organize-main.workflow.yaml`]: `kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: start, type: core.start }\n  - { id: count, type: core.run-pipeline, with: { pipeline: organize-count } }\nlinks:\n  - { from: start, to: count }\n`,
  [`${dir}/organize-notes.csv`]: "a;b\n",
  // A file from before ADR 0032, without the ending of its kind.
  [`${dir}/organize-dev.yaml`]: "kind: Environment\napiVersion: runnel/v1\n",
  [`triggers/${dir}/organize-main.trigger.yaml`]: `kind: Trigger\napiVersion: runnel/v1\ntype: interval\nworkflow: organize-main\nenabled: false\nwith:\n  every: 1h\n`,
};

const tree = (page: Page) => page.getByRole("tree", { name: "Project files" });
const row = (page: Page, name: string) => tree(page).getByRole("treeitem", { name, exact: true }).locator(":scope > div").first();
const text = async (page: Page, path: string) => (await page.request.get(`/api/v1/files/${path}`)).text();

test.beforeAll(async ({ request }) => {
  for (const [path, content] of Object.entries(files)) {
    expect((await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data: content })).ok()).toBe(true);
  }
});

test.afterAll(async ({ request }) => {
  for (const f of [
    "triggers/zz-organize/organize-main.trigger.yaml",
    "zz-organize/organize-start.workflow.yaml",
    "zz-organize/organize-main.workflow.yaml",
    "zz-organize/shared/organize-count.pipeline.yaml",
    "zz-organize/shared/organize-notes.csv",
    "zz-organize/organize-crm.connection.yaml",
    "zz-organize/organize-dev.yaml",
    "zz-organize/organize-dev.environment.yaml",
  ]) {
    await request.delete(`/api/v1/files/${f}`, { headers: { "If-Match": "*" } });
  }
  for (const f of ["triggers/zz-organize", "zz-organize/shared", "zz-organize"]) await request.delete(`/api/v1/folders/${f}`);
});

test("moves a file to a new folder without changing references", async ({ page }) => {
  await page.goto("/");
  await row(page, "organize-count.pipeline.yaml").click({ button: "right" });
  await page.getByRole("menu", { name: "Actions for organize-count.pipeline.yaml" }).getByRole("menuitem", { name: "Move to…" }).click();
  const move = page.getByRole("dialog", { name: "Move organize-count.pipeline.yaml" });
  // The current folder can only be chosen to create a folder in it.
  await move.getByRole("option", { name: dir, exact: true }).click();
  await expect(move.getByRole("button", { name: "Move", exact: true })).toBeDisabled();
  await move.getByRole("option", { name: "(project)", exact: true }).click();
  await expect(move).toContainText("New path: organize-count.pipeline.yaml");
  // The new folder is created in the selected one.
  await move.getByRole("button", { name: "New folder" }).click();
  const name = move.getByRole("textbox", { name: "Name of the new folder" });
  await name.fill(`${dir}/x`);
  await name.press("Enter");
  await expect(move).toContainText("must not be empty or contain /");
  await move.getByRole("option", { name: dir, exact: true }).click();
  await name.fill("shared");
  await name.press("Enter");
  await expect(move.getByRole("option", { name: `${dir}/shared` })).toHaveAttribute("aria-selected", "true");
  await expect(move).toContainText(`New path: ${dir}/shared/organize-count.pipeline.yaml`);
  await move.getByRole("button", { name: "Move", exact: true }).click();

  // The name stays (ADR 0032): the workflow that calls it by name is not asked about.
  await expect(row(page, "shared")).toBeVisible();
  await expect(tree(page).getByRole("treeitem", { name: "shared" }).getByRole("treeitem", { name: "organize-count.pipeline.yaml" })).toBeVisible();
  await expect(page.getByRole("dialog", { name: "Update the references?" })).toHaveCount(0);
  expect(await text(page, `${dir}/organize-main.workflow.yaml`)).toContain("{ pipeline: organize-count }");
});

test("reads triggers in subfolders and renames the workflow they start", async ({ page }) => {
  await page.goto("/");
  // The trigger in triggers/zz-organize/ is a trigger file without problems (the folder
  // below the top level starts closed).
  await tree(page).getByRole("treeitem", { name: "triggers" }).getByRole("treeitem", { name: dir }).locator(":scope > div").click();
  await tree(page).getByRole("treeitem", { name: "triggers" }).getByRole("treeitem", { name: "organize-main.trigger.yaml" }).click();
  await expect(page.getByRole("tab", { name: /organize-main\.trigger\.yaml/ })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByTestId("crumbs")).toHaveAttribute("data-kind", "Trigger");
  await expect(page.getByTestId("error-count")).toHaveCount(0);

  // Renaming the workflow offers to change the name in the trigger.
  await row(page, "organize-main.workflow.yaml").press("F2");
  const input = tree(page).getByRole("textbox", { name: "New name of organize-main.workflow.yaml" });
  await input.fill("organize-start");
  await input.press("Enter");
  const refs = page.getByRole("dialog", { name: "Update the references?" });
  await expect(refs).toContainText(`organize-main.workflow.yaml is renamed to ${dir}/organize-start.workflow.yaml. 1 file refers to it by its old name:`);
  await expect(refs.getByTestId("references")).toContainText(`triggers/${dir}/organize-main.trigger.yaml – trigger`);
  await expect(refs.locator("del")).toHaveText("organize-main");
  await expect(refs.locator("ins")).toHaveText("organize-start");
  await refs.getByRole("button", { name: "Rename and update 1 reference" }).click();
  await expect(row(page, "organize-start.workflow.yaml")).toBeVisible();
  expect(await text(page, `triggers/${dir}/organize-main.trigger.yaml`)).toContain("workflow: organize-start\n");
  // The open tab of the trigger shows the new text.
  await page.getByRole("button", { name: "YAML", exact: true }).click();
  await expect.poll(() => editorText(page)).toContain("workflow: organize-start");
});

// A file of an old project gets the ending of its kind (ADR 0032): the name is typed with it.
test("renames a file without an ending to a building block", async ({ page }) => {
  await page.goto("/");
  await row(page, "organize-dev.yaml").press("F2");
  const input = tree(page).getByRole("textbox", { name: "New name of organize-dev.yaml" });
  await expect(input).toHaveValue("organize-dev.yaml");
  // The name of the block is checked without the ending.
  await input.fill("Organize.environment.yaml");
  await input.press("Enter");
  await expect(tree(page)).toContainText("Use lowercase letters, digits and “-”, starting with a letter");
  await input.fill("organize-dev.environment.yaml");
  await input.press("Enter");
  await expect(row(page, "organize-dev.environment.yaml")).toBeVisible();
  expect(await text(page, `${dir}/organize-dev.environment.yaml`)).toBe("kind: Environment\napiVersion: runnel/v1\n");
});

// Building blocks go into any folder (ADR 0032): New connection… in the menu of a folder.
test("creates a connection in the folder of its topic", async ({ page, request }) => {
  await page.goto("/");
  // The folder in the project folder, not triggers/zz-organize.
  await tree(page).getByRole("treeitem", { name: dir, exact: true }).last().locator(":scope > div").first().click({ button: "right" });
  await page.getByRole("menu", { name: `Actions for ${dir}` }).getByRole("menuitem", { name: "New connection…" }).click();
  const dialog = page.getByRole("dialog", { name: "New connection" });
  await dialog.getByRole("textbox", { name: "Name" }).fill("organize-crm");
  await expect(dialog).toContainText(`Creates ${dir}/organize-crm.connection.yaml`);
  await dialog.getByRole("radio", { name: /SQLite/ }).click();
  await dialog.getByRole("button", { name: "Create" }).click();
  await expect(page.getByTestId("connection-form").getByRole("heading", { name: "organize-crm" })).toBeVisible();
  expect(await (await request.get(`/api/v1/files/${dir}/organize-crm.connection.yaml`)).text()).not.toContain("name:");
  await expect(tree(page).getByRole("treeitem", { name: "organize-crm.connection.yaml" })).toContainText("sqlite");
});

test("moves a file by dragging it onto a folder", async ({ page }) => {
  await page.goto("/");
  await row(page, "organize-notes.csv").dragTo(row(page, "shared"));
  await expect(tree(page).getByRole("treeitem", { name: "shared" }).getByRole("treeitem", { name: "organize-notes.csv" })).toBeVisible();
  expect(await text(page, `${dir}/shared/organize-notes.csv`)).toBe("a;b\n");
  // Dropping into its own folder changes nothing.
  await row(page, "organize-notes.csv").dragTo(row(page, "organize-count.pipeline.yaml"));
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(tree(page).getByRole("treeitem", { name: "shared" }).getByRole("treeitem", { name: "organize-notes.csv" })).toBeVisible();
});
