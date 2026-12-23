import { expect, test } from "@playwright/test";

// After "New from template" (E32c2, mockup design/mockups/e32-templates.html, states entry and
// created): the start of an empty project, the recipe beside the canvas, the message and the
// secret without a value in the tab "Problems". Against an empty project with a catalog of
// its own (e2e/serve-templates.mjs --empty).
test.use({ baseURL: "http://127.0.0.1:7384" });
// The first test needs the project empty; the second creates files in it.
test.describe.configure({ mode: "serial" });

test("New workflow from the start of an empty project names it in the explorer", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("button", { name: "New workflow" }).click();
  await expect(page.getByRole("textbox", { name: "Name of the new workflow" })).toBeFocused();
  // Escape creates nothing: the project stays empty.
  await page.keyboard.press("Escape");
});

test("an empty project starts from a template; the recipe and the missing secret follow", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "Start your project" })).toBeVisible();
  await page.getByRole("button", { name: "New from template…" }).click();
  const dialog = page.getByRole("dialog", { name: "New from template" });
  await dialog.getByRole("option", { name: /^Webhook/ }).click();
  await dialog.getByRole("textbox", { name: "Name" }).fill("github-hooks");
  await expect(dialog).toContainText("✔ free");
  await dialog.getByRole("button", { name: "Create" }).click();
  await expect(dialog).toBeHidden();

  const toast = page.getByRole("status").filter({ hasText: "Created github-hooks" });
  await expect(toast).toContainText("Created github-hooks from Webhook: 2 files.");
  await expect(toast).toContainText("Nothing was run; the trigger is off.");

  const recipe = page.getByRole("complementary", { name: "Recipe" });
  await expect(recipe).toContainText("Recipe · Webhook");
  await expect(recipe).toContainText("github-hooks/github-hooks.trigger.yaml · off");
  await expect(recipe.getByTestId("recipe")).toContainText("Set the secret HOOK_SECRET");

  // The main file is open; its tab "Problems" asks for the secret the trigger needs.
  await expect(page.getByRole("tab", { name: /github-hooks\.workflow\.yaml/ })).toHaveAttribute("aria-selected", "true");
  await page.getByRole("button", { name: /^Problems 1/ }).click();
  const row = page.getByRole("table", { name: "Problems" }).getByRole("row").filter({ hasText: "HOOK_SECRET" });
  await expect(row).toContainText("Secret HOOK_SECRET is not set in the local secret store of this project (dev, prod).");
  await expect(row).toContainText("github-hooks/github-hooks.trigger.yaml");
  await row.getByRole("button", { name: "Set secret…" }).click();
  const set = page.getByRole("dialog", { name: "Set value" });
  await expect(set).toContainText("HOOK_SECRET");
  await page.keyboard.press("Escape");

  // The recipe opens the files it created and closes.
  await recipe.getByRole("button", { name: "Open" }).first().click();
  await expect(page.getByRole("tab", { name: /github-hooks\.trigger\.yaml/ })).toHaveAttribute("aria-selected", "true");
  await recipe.getByRole("button", { name: "Close the recipe" }).click();
  await expect(recipe).toBeHidden();
});

test("a workflow asks for the missing secret of the connection it uses, also through a pipeline", async ({ page, request }) => {
  const head = (kind: string) => `kind: ${kind}\napiVersion: runnel/v1\n`;
  const put = async (path: string, data: string) => expect((await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data })).ok()).toBe(true);
  await put("crm/crm.connection.yaml", `${head("Connection")}type: postgres\nwith:\n  host: localhost\n  database: crm\n  user: crm\n  password: \${secret:CRM_PASSWORD}\n`);
  await put("crm/crm.pipeline.yaml", `${head("Pipeline")}transforms:\n  - id: read\n    type: db.table-input\n    with: { connection: crm, sql: SELECT 1 AS a }\n`);
  await put("crm/crm.workflow.yaml", `${head("Workflow")}actions:\n  - id: start\n    type: core.start\n  - id: load\n    type: core.run-pipeline\n    with: { pipeline: crm }\nlinks:\n  - { from: start, to: load }\n`);
  await page.goto("/");
  const row = page.getByRole("table", { name: "Problems" }).getByRole("row").filter({ hasText: "CRM_PASSWORD" });
  for (const file of ["crm.workflow.yaml", "crm.pipeline.yaml"]) {
    await page.getByRole("tree", { name: "Project files" }).getByText(file, { exact: true }).click();
    await page.getByRole("button", { name: /^Problems/ }).click();
    await expect(row).toContainText("crm/crm.connection.yaml");
  }
  // Once it has a value, the warning is gone.
  await row.getByRole("button", { name: "Set secret…" }).click();
  const set = page.getByRole("dialog", { name: "Set value" });
  await page.keyboard.type("e2e-value"); // the field has the focus
  await set.getByRole("button", { name: "Set value", exact: true }).click();
  await expect(set).toBeHidden();
  await expect(row).toHaveCount(0);
});
