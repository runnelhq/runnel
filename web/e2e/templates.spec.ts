import { expect, test, type Page } from "@playwright/test";

// The dialog "New from template" (E32c1, mockup design/mockups/e32-templates.html) against a
// catalog of its own on this computer and a copy of examples/hello (e2e/serve-templates.mjs).
const withCatalog = "http://127.0.0.1:7386";
const noCatalog = "http://127.0.0.1:7385";

async function openDialog(page: Page, count?: string) {
  await page.goto("/");
  await page.getByRole("button", { name: "New", exact: true }).click();
  const item = page.getByRole("menu", { name: "New" }).getByRole("menuitem", { name: /^From template…/ });
  if (count !== undefined) await expect(item).toHaveText(`From template…${count}`);
  await item.click();
  return page.getByRole("dialog", { name: "New from template" });
}

const option = (page: Page, name: string) => page.getByRole("listbox", { name: "Templates" }).getByRole("option", { name: new RegExp(`^${name}`) });

test.describe("with a catalog", () => {
  test.use({ baseURL: withCatalog });

  test("a template with variables does not discard unsaved changes of project.yaml", async ({ page }) => {
    // Another test may have added the variable already: the check of the name says that it is new.
    await page.route("**/api/v1/templates/weather", async (route) => {
      if (route.request().method() !== "POST") return route.continue();
      const answer = await route.fetch();
      const body = (await answer.json()) as Record<string, unknown>;
      await route.fulfill({ response: answer, json: { ...body, variables: ["WEATHER_URL"] } });
    });
    await page.goto("/");
    await page.getByRole("tree").getByText("project.yaml", { exact: true }).click();
    await page.getByRole("button", { name: "YAML", exact: true }).click();
    await page.getByTestId("yaml-editor").locator(".cm-line").first().click();
    await page.keyboard.press("End");
    await page.keyboard.type(" # mine");
    await expect(page.getByTestId("unsaved")).toBeVisible();

    await page.getByRole("button", { name: "New", exact: true }).click();
    await page.getByRole("menu", { name: "New" }).getByRole("menuitem", { name: /^From template…/ }).click();
    const dialog = page.getByRole("dialog", { name: "New from template" });
    await dialog.getByRole("option", { name: /^Weather/ }).click();
    await dialog.getByRole("textbox", { name: "Name" }).fill("weather-unsaved");
    await expect(dialog).toContainText("✔ free");
    await dialog.getByRole("button", { name: "Create" }).click();
    await expect(dialog).toContainText("Save or close project.yaml first: it has unsaved changes");
    await page.keyboard.press("Escape");
    await expect(page.getByTestId("unsaved")).toBeVisible();
    await expect(page.getByTestId("yaml-editor")).toContainText("# mine");
  });

  test("creates a solution with several files and a variable", async ({ page, request }) => {
    const dialog = await openDialog(page, "4");
    await expect(dialog.getByRole("button", { name: /^All/ })).toHaveText("All 4");
    await expect(dialog.getByRole("button", { name: /^Solutions/ })).toHaveText("Solutions 3");
    await expect(option(page, "Weather")).toHaveAttribute("aria-selected", "true");
    await expect(dialog.getByTestId("template-meta")).toHaveText("2 files · 1 variable");
    await expect(dialog.getByTestId("template-recipe")).toContainText("Run weather/weather.workflow.yaml");

    const name = dialog.getByRole("textbox", { name: "Name" });
    await name.fill("zz-weather");
    await expect(dialog).toContainText("✔ free");
    await expect(dialog.getByTestId("template-summary")).toHaveText(
      "Creates 2 files in zz-weather/ and adds 1 variable to project.yaml. Nothing is overwritten and nothing runs.",
    );
    // The files as they will be written: the name highlighted in the folder, the names and the content.
    await dialog.getByRole("tab", { name: /^Files/ }).click();
    await expect(dialog.getByTestId("template-files")).toContainText("zz-weather/new folder");
    await dialog.getByRole("button", { name: "zz-weather.connection.yaml" }).click();
    await expect(dialog.getByTestId("template-code")).toContainText("type: http");
    await dialog.getByRole("button", { name: "zz-weather.workflow.yaml" }).click();
    // {{ … }} of an expression stays as it is; {name} is replaced.
    await expect(dialog.getByTestId("template-code")).toContainText('message: "Weather of zz-weather: {{ 1 + 1 }}"');
    await expect(dialog.getByTestId("template-name").first()).toHaveText("zz-weather");
    await dialog.getByRole("tab", { name: /^project\.yaml/ }).click();
    await expect(dialog.locator("[data-added]")).toContainText(["WEATHER_URL: https://weather.example/v1/"]);
    await expect(dialog.getByTestId("template-need").filter({ hasText: "WEATHER_URL" })).toContainText("new");
    await expect(dialog.getByTestId("template-need").filter({ hasText: "A new http connection" })).toHaveCount(1);

    await dialog.getByRole("button", { name: "Create" }).click();
    await expect(dialog).toBeHidden();
    await expect(page.getByRole("tab", { name: /zz-weather\.workflow\.yaml/ })).toHaveAttribute("aria-selected", "true");
    const tree = page.getByRole("tree", { name: "Project files" });
    await expect(tree.getByRole("treeitem", { name: "zz-weather.connection.yaml", exact: true })).toBeVisible();
    expect(await (await request.get("/api/v1/files/project.yaml")).text()).toContain("WEATHER_URL: https://weather.example/v1/");

    // Created once: the same name is taken now.
    const again = await openDialog(page);
    await again.getByRole("textbox", { name: "Name" }).fill("zz-weather");
    await expect(again.getByTestId("template-conflicts")).toContainText("zz-weather/zz-weather.workflow.yaml");
    await expect(again.getByRole("button", { name: "Create" })).toBeDisabled();
  });

  test("names taken, invalid names and a trigger that stays off", async ({ page }) => {
    const dialog = await openDialog(page);
    await option(page, "Webhook").click();
    await expect(dialog.getByTestId("template-meta")).toHaveText("2 files · 1 secret");
    const name = dialog.getByRole("textbox", { name: "Name" });
    // A workflow named hello is in the project already.
    await name.fill("hello");
    await expect(dialog.getByTestId("template-conflicts")).toContainText("hello");
    await expect(dialog.getByTestId("template-summary")).toHaveText("Nothing can be created with this name.");
    await expect(dialog.getByRole("button", { name: "Create" })).toBeDisabled();
    await dialog.getByRole("button", { name: "hello-2" }).click();
    await expect(name).toHaveValue("hello-2");
    await expect(dialog).toContainText("✔ free");
    await expect(dialog.getByRole("button", { name: "Create" })).toBeEnabled();

    await name.fill("Bad Name");
    await expect(dialog).toContainText("Use lower-case letters, digits and single dashes");
    await expect(dialog.getByRole("button", { name: "Create" })).toBeDisabled();

    await expect(dialog.getByTestId("template-need").filter({ hasText: "HOOK_SECRET" })).toContainText("! not set");
    await expect(dialog.getByTestId("template-need").filter({ hasText: "created switched off" })).toContainText("Type http");
    await dialog.getByRole("tab", { name: /^Files/ }).click();
    // An invalid name is not filled in.
    await expect(dialog.getByTestId("template-files")).toContainText("{name}.trigger.yaml");
    await dialog.getByRole("button", { name: "{name}.trigger.yaml" }).click();
    await expect(dialog).toContainText("Triggers are always created switched off");
    await expect(dialog.locator("[data-mark]")).toHaveText([/enabled: false/]);
    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
  });

  test("marks programs and filters by kind", async ({ page }) => {
    const dialog = await openDialog(page);
    await dialog.getByRole("button", { name: /^Workflows/ }).click();
    await expect(page.getByRole("listbox", { name: "Templates" }).getByRole("option")).toHaveCount(1);
    await option(page, "Archive").click();
    await expect(dialog.getByTestId("template-need").filter({ hasText: "shell.run" })).toContainText("! 1 step");
    await dialog.getByRole("tab", { name: /^Files/ }).click();
    await expect(dialog).toContainText("Runs a program on this computer");
    await expect(dialog.locator("[data-mark]").first()).toContainText("type: shell.run");

    await dialog.getByRole("button", { name: /^All/ }).click();
    await dialog.getByRole("textbox", { name: "Search templates" }).fill("weather");
    await expect(page.getByRole("listbox", { name: "Templates" }).getByRole("option")).toHaveCount(1);
  });

  test("a template whose files do not match the catalog cannot be created", async ({ page }) => {
    const dialog = await openDialog(page);
    await option(page, "Broken").click();
    await expect(dialog).toContainText("This template cannot be loaded");
    await expect(dialog).toContainText("see the server log");
    await expect(dialog.getByRole("button", { name: "Create" })).toBeDisabled();
  });

  test("offline: the stored templates with a banner", async ({ page }) => {
    await page.route("**/api/v1/templates", async (route) => {
      const res = await route.fetch();
      await route.fulfill({ response: res, json: { ...(await res.json()), offline: true, checked: "2026-12-12T08:00:00Z" } });
    });
    const dialog = await openDialog(page);
    await expect(dialog).toContainText("! offline");
    await expect(dialog.getByRole("status").first()).toContainText("These are the templates stored on 12 Dec 2026");
    await expect(option(page, "Weather")).toBeVisible();
  });
});

test.describe("without a catalog", () => {
  test.use({ baseURL: noCatalog });

  test("says that the catalog cannot be reached", async ({ page }) => {
    const dialog = await openDialog(page, "");
    await expect(dialog).toContainText("The template catalog cannot be reached");
    await expect(dialog.getByRole("button", { name: "Try again" })).toBeVisible();
    await expect(dialog.getByRole("button", { name: "Create" })).toBeDisabled();
  });
});

test.describe("catalog off", () => {
  // e2e/serve.mjs turns the catalog off.
  test.use({ baseURL: "http://127.0.0.1:7390" });

  test("says that the catalog is turned off", async ({ page }) => {
    const dialog = await openDialog(page, "");
    await expect(dialog).toContainText("The template catalog is turned off");
    await expect(dialog.getByRole("button", { name: "Try again" })).toHaveCount(0);
  });
});
