import type { Page } from "@playwright/test";
import { expect, test } from "./copy";

// The sections of the file forms fold with a click on their title: connections, triggers,
// environments and project.yaml. Against the server on a temporary copy of examples/hello
// (e2e/copy.ts, one per worker).
const connection = "connections/e2e-sections.connection.yaml";

test.beforeAll(async ({ request }) => {
  const data = "kind: Connection\napiVersion: runnel/v1\ntype: http\nwith:\n  baseUrl: https://api.example.com/\n";
  expect((await request.put(`/api/v1/files/${connection}`, { headers: { "If-Match": "*" }, data })).ok()).toBe(true);
});

test.afterAll(async ({ request }) => {
  await request.delete(`/api/v1/files/${connection}`, { headers: { "If-Match": "*" } });
});

async function open(page: Page, file: string, form: string) {
  await page.goto("/");
  await page.getByRole("tree").getByText(file, { exact: true }).click();
  const f = page.getByTestId(form);
  await expect(f).toBeVisible();
  return f;
}

for (const [file, form, first] of [
  ["e2e-sections.connection.yaml", "connection-form", "API"],
  ["answer.trigger.yaml", "trigger-form", "When"],
  ["prod.environment.yaml", "settings-form", "Environment"],
  ["project.yaml", "settings-form", "Project"],
]) {
  test(`folds every section of ${file}`, async ({ page }) => {
    // On every system, and waited for below: the section of project.yaml for the service comes once this is loaded.
    await page.route("**/api/v1/services", (route) =>
      route.fulfill({ json: { supported: true, services: [], setup: { dir: "C:\\flows", name: "runnel", port: 7300, listenerPort: 7301 } } }),
    );
    const f = await open(page, file, form);
    await expect(f.getByRole("region", { name: first })).toBeVisible();
    if (file === "project.yaml") await expect(f.getByRole("region", { name: "Windows service" })).toBeVisible();
    const titles = f.locator("section > h3 > button");
    const n = await titles.count();
    expect(n).toBeGreaterThan(1);
    for (let i = 0; i < n; i++) {
      const title = titles.nth(i);
      const content = title.locator("xpath=ancestor::section/div");
      const was = await title.getAttribute("aria-expanded");
      for (const expanded of was === "true" ? ["false", "true"] : ["true", "false"]) {
        await title.click();
        await expect(title).toHaveAttribute("aria-expanded", expanded);
        await expect(content).toBeVisible({ visible: expanded === "true" });
      }
    }
  });
}

test("a folded section opens when a problem appears in it", async ({ page }) => {
  const f = await open(page, "answer.trigger.yaml", "trigger-form");
  const path = f.locator('[data-field="with.path"]');
  const title = f.getByRole("button", { name: "When", exact: true });
  // Leaving the field writes the value; its problem arrives when the section is folded.
  await path.getByRole("textbox").fill("answer");
  await title.click();
  await expect(path.getByRole("alert")).toContainText("must start with /");
  await expect(title).toHaveAttribute("aria-expanded", "true");
  await expect(path.getByRole("textbox")).toHaveText("answer");
  // It can be folded with the problem in it.
  await title.click();
  await expect(path).toBeHidden();
});
