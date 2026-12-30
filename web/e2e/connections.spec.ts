import type { Page } from "@playwright/test";
import { expect, test } from "./copy";
import { choose, editorText, expectChosen, fillCode, optionsOf } from "./editor";

// Connections in the editor without a form of their own (quality round before S39b):
// the choice of connection: in the panel, SQL over several lines, and the fields of the
// connection type in the YAML editor and the Reference. Against the server on a temporary
// copy of examples/hello (e2e/copy.ts, one per worker).
test.describe.configure({ mode: "serial" });

const files: Record<string, string> = {
  "connections/e2e-shop.connection.yaml": "kind: Connection\napiVersion: runnel/v1\ndescription: e2e-shop\ntype: sqlite\nwith:\n  path: out/e2e.db\n",
  "connections/e2e-api.connection.yaml": "kind: Connection\napiVersion: runnel/v1\ndescription: e2e-api\ntype: http\nwith:\n  baseUrl: https://api.example.com/\n",
  "workflows/e2e-db.workflow.yaml": `kind: Workflow
apiVersion: runnel/v1
description: e2e-db
actions:
  - id: start
    type: core.start
  - id: count
    type: db.query
    with:
      connection: e2e-shop
      sql: |-
        SELECT COUNT(*)
        FROM orders
links:
  - { from: start, to: count }
`,
};

test.beforeEach(async ({ request }) => {
  for (const [path, data] of Object.entries(files)) {
    expect((await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data })).ok()).toBe(true);
  }
});

test.afterAll(async ({ request }) => {
  for (const path of Object.keys(files)) await request.delete(`/api/v1/files/${path}`, { headers: { "If-Match": "*" } });
});

const panel = (page: Page) => page.getByRole("region", { name: "Properties" });
const field = (page: Page, key: string) => panel(page).locator(`[data-field="${key}"]`);

test("the panel offers the connections of a fitting type and shows SQL on several lines", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("tree").getByText("e2e-db.workflow.yaml", { exact: true }).click();
  await page.getByTestId("node-count").click();
  const choice = field(page, "with.connection").getByRole("combobox");
  await expectChosen(choice, "e2e-shop");
  // Only the types of databases fit db.query: the http connection is not offered.
  await expect.poll(() => optionsOf(choice)).toContain("e2e-shop connections/ · sqlite"); // once the connections are loaded
  const offered = await optionsOf(choice);
  expect(offered[0]).toBe("Not set");
  expect(offered.join("\n")).not.toContain("e2e-api");
  await expect(field(page, "with.sql").getByRole("textbox")).toHaveText(/SELECT COUNT\(\*\)\s*FROM orders/);

  // SQL is passed as written: no expressions are offered, neither in the field nor in the larger editor.
  const sql = field(page, "with.sql");
  await sql.getByRole("textbox").click();
  await page.keyboard.press("Control+End");
  await page.keyboard.type(" WHERE a = '{{");
  await expect(sql.getByRole("textbox")).toHaveText(/WHERE a = '\{\{$/);
  await page.keyboard.press("Control+Space");
  await expect(page.getByRole("listbox")).toHaveCount(0);
  await expect(sql).toContainText("the statement must not contain");
  await sql.getByRole("button", { name: "Open the larger editor" }).click();
  const larger = page.getByRole("dialog", { name: /^Edit SQL/i });
  await expect(larger.getByRole("textbox")).toHaveCount(1); // no search of the reference
  await expect(larger.getByRole("list", { name: "Reference" })).toHaveCount(0);
  await expect(larger).not.toContainText("Try it");
  await fillCode(larger.getByRole("textbox"), "SELECT COUNT(*)\nFROM orders\nWHERE a = @a");
  await larger.getByRole("button", { name: /^Apply/ }).click();
  await expect(sql.getByRole("textbox")).toHaveText(/WHERE a = @a$/);
  await expect(sql).not.toContainText("the statement must not contain");

  // "Not set" removes the field.
  await choose(choice, "");
  await page.getByRole("button", { name: "YAML", exact: true }).click();
  await expect.poll(() => editorText(page)).not.toContain("connection:");
});

test("a connection that is missing or of another type stays selectable and is marked", async ({ page, request }) => {
  for (const [name, mark] of [["e2e-gone", "e2e-gone (not found)"], ["e2e-api", "e2e-api (type http does not fit)"]]) {
    const wf = files["workflows/e2e-db.workflow.yaml"].replace("connection: e2e-shop", `connection: ${name}`);
    await request.put("/api/v1/files/workflows/e2e-db.workflow.yaml", { headers: { "If-Match": "*" }, data: wf });
    await page.goto("/");
    await page.getByRole("tree").getByText("e2e-db.workflow.yaml", { exact: true }).click();
    await page.getByTestId("node-count").click();
    const choice = field(page, "with.connection").getByRole("combobox");
    await expectChosen(choice, name);
    await expect(choice).toHaveText(mark);
  }
});

test("a connection file suggests the fields of its type", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("tree").getByText("e2e-api.connection.yaml", { exact: true }).click();
  await page.getByRole("button", { name: "YAML", exact: true }).click();
  await expect(page.getByTestId("yaml-editor")).toBeVisible();
  // The Reference lists the fields of http under with:.
  const ref = page.getByRole("region", { name: "Reference" });
  const http = ref.getByRole("group", { name: "with: for http" });
  await expect(http.getByTestId("field-with.baseUrl")).toContainText("✔ line");
  await expect(http.getByTestId("field-with.auth")).toBeVisible();

  // Typing under with: suggests them, with their values.
  await page.getByTestId("yaml-editor").locator(".cm-line").nth(5).click();
  await page.keyboard.press("End");
  await page.keyboard.press("Enter");
  await page.keyboard.type("au");
  const options = page.locator(".cm-tooltip.rx-complete li .cm-completionLabel");
  await expect(options).toHaveText(["auth"]);
  await page.waitForTimeout(100);
  await page.keyboard.press("Enter");
  await page.keyboard.press("Control+Space");
  await expect(options).toContainText(["none", "bearer", "basic", "apiKey", "oauth2"]);
  await page.keyboard.press("Escape");
  // Hover describes a field of the type.
  await page.getByTestId("yaml-editor").getByText("baseUrl", { exact: true }).hover();
  await expect(page.getByTestId("yaml-hover")).toContainText("Base address of the API");
});

// The form of a connection (mockup S39b, S39c2a): fields of the type in sections, only
// those of the chosen sign-in; a change writes only its line; Test connection with the
// environment shows the result above the form.
test("edits a connection in the form and tests it", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("tree").getByText("e2e-api.connection.yaml", { exact: true }).click();
  const form = page.getByTestId("connection-form");
  await expect(form.getByRole("heading", { name: "e2e-api" })).toBeVisible();
  await expect(form).toContainText("HTTP API");
  await expect(form.getByRole("region", { name: "API" }).locator('[data-field="with.baseUrl"]').getByRole("textbox")).toHaveText("https://api.example.com/");
  // Only the fields of the chosen sign-in: none shows no token.
  const signIn = form.getByRole("region", { name: "Sign-in" });
  await expect(signIn.locator('[data-field="with.token"]')).toHaveCount(0);
  await choose(signIn.locator('[data-field="with.auth"]').getByRole("combobox"), "bearer");
  await expect(signIn.locator('[data-field="with.token"]')).toBeVisible();
  // "More" is folded.
  const more = form.getByRole("region", { name: "More" });
  await expect(more).toContainText("headers");
  await expect(more.locator('[data-field="with.headers"]')).toHaveCount(0);
  // The change went into the text: one new line, the rest as it was.
  await page.getByRole("button", { name: "YAML", exact: true }).click();
  await expect.poll(() => editorText(page)).toBe(files["connections/e2e-api.connection.yaml"] + "  auth: bearer\n");
  await page.getByRole("button", { name: "Form", exact: true }).click();

  // Test connection: the saved file, with the environment chosen beside the button.
  await page.route("**/api/v1/connections/e2e-api/test", async (route) => {
    expect(route.request().postDataJSON()).toEqual({ environment: "prod" });
    await route.fulfill({ json: { ok: false, message: "GET https://api.example.com/: the API refused the sign-in (401 Unauthorized)", environment: "prod", durationMs: 120 } });
  });
  await choose(page.getByRole("combobox", { name: "Environment of the test" }), "prod");
  await page.getByRole("button", { name: "Test connection" }).click();
  const result = page.getByTestId("test-result");
  await expect(result).toContainText("✖");
  await expect(result).toContainText("The test failed");
  await expect(result).toContainText("Environment prod · GET https://api.example.com/: the API refused the sign-in (401 Unauthorized)");
});

test("Ctrl+S right after typing in the form saves the last change (#556)", async ({ page, request }) => {
  // The answers of the form come late, as on a slow server: saving waits for them.
  await page.route("**/api/v1/forms/edit", async (route) => {
    if (route.request().postDataJSON().set) await new Promise((r) => setTimeout(r, 400));
    await route.continue();
  });
  await page.goto("/");
  await page.getByRole("tree").getByText("e2e-api.connection.yaml", { exact: true }).click();
  const form = page.getByTestId("connection-form");
  const url = form.getByRole("region", { name: "API" }).locator('[data-field="with.baseUrl"]').getByRole("textbox");
  await expect(url).toHaveText("https://api.example.com/");
  // Typing and saving at once: the input still waits for the pause, the field keeps the focus.
  await url.click();
  await page.keyboard.press("End");
  await page.keyboard.type("v2/");
  await page.keyboard.press("Control+s");
  // The file on the server gets the new address, and nothing is left unsaved afterwards.
  const saved = () => request.get("/api/v1/files/connections/e2e-api.connection.yaml").then((r) => r.text());
  await expect.poll(saved).toBe(files["connections/e2e-api.connection.yaml"].replace("https://api.example.com/", "https://api.example.com/v2/"));
  await expect(page.getByTestId("unsaved")).toHaveCount(0);
  await expect(page.getByRole("tab", { name: /e2e-api\.connection\.yaml/ })).not.toHaveAttribute("data-dirty");
});

test("tests a database connection for real", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("tree").getByText("e2e-shop.connection.yaml", { exact: true }).click();
  await page.getByRole("button", { name: "Test connection" }).click();
  // The file does not exist: the test says a run creates it, and creates nothing.
  await expect(page.getByTestId("test-result")).toContainText("✔");
  await expect(page.getByTestId("test-result")).toContainText("does not exist yet; a run creates it");
});

// Secret fields (mockup S39f, S39c2b): the reference with its state per environment, a
// choice of names, a warning for plain text; never a value.
test("shows secrets by reference and warns about plain text", async ({ page, request }) => {
  const path = "connections/e2e-secret.connection.yaml";
  const text = "kind: Connection\napiVersion: runnel/v1\ndescription: e2e-secret\ntype: http\nwith:\n  baseUrl: https://api.example.com/\n  auth: bearer\n  token: ${secret:env/RUNNEL_E2E_NOT_SET}\n";
  await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data: text });
  try {
    await page.goto("/");
    await page.getByRole("tree").getByText("e2e-secret.connection.yaml", { exact: true }).click();
    const token = page.getByTestId("connection-form").locator('[data-field="with.token"]');
    await expect(token.getByTestId("secret")).toContainText("${secret:env/RUNNEL_E2E_NOT_SET}");
    await expect(token.getByTestId("secret-state-dev")).toContainText("⚠ dev missing");

    // Choose another name: a new one is offered with what it will be.
    await token.getByRole("button", { name: "Change…" }).click();
    const picker = page.getByRole("dialog", { name: "Choose a secret" });
    await picker.getByRole("textbox", { name: "Name of the secret" }).fill("e2e-token");
    await picker.getByRole("button", { name: /Use new secret/ }).click();
    await expect(token.getByTestId("secret")).toContainText("${secret:e2e-token}");
    // The state comes from the saved files: after saving, the default store of hello is
    // local (S39d), where the secret is not set.
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByRole("button", { name: "Save", exact: true })).toBeDisabled();
    await page.goto("/");
    await page.getByRole("tree").getByText("e2e-secret.connection.yaml", { exact: true }).click();
    await expect(token.getByTestId("secret-state-dev")).toContainText("⚠ dev missing");

    // Plain text is shown with a warning.
    await token.getByRole("button", { name: "Change…" }).click();
    await page.getByRole("button", { name: /Edit as text/ }).click();
    const input = token.getByRole("textbox");
    await input.fill("Pa55word");
    await input.press("Enter");
    await expect(token.getByTestId("plaintext")).toContainText("Plain text in a secret field.");
    await page.getByRole("button", { name: "YAML", exact: true }).click();
    await expect.poll(() => editorText(page)).toContain("  token: Pa55word\n");
  } finally {
    await request.delete(`/api/v1/files/${path}`, { headers: { "If-Match": "*" } });
  }
});

// The explorer shows connections with the sign of their type; New → Connection asks for
// name and type and creates the file with the required fields (mockup S39b, "new").
test("creates a connection and shows its type in the explorer", async ({ page, request }) => {
  await page.goto("/");
  const row = page.getByRole("tree").getByRole("treeitem", { name: "e2e-api.connection.yaml" });
  await expect(row).toContainText("http");
  await page.getByRole("button", { name: "New", exact: true }).click();
  await page.getByRole("menu", { name: "New" }).getByRole("menuitem", { name: /^Connection/ }).click();
  const dialog = page.getByRole("dialog", { name: "New connection" });
  // The name is the file name (ADR 0032): lowercase letters, digits and "-", unique among the connections.
  await dialog.getByRole("textbox", { name: "Name" }).fill("E2E_new");
  await expect(dialog).toContainText("Use lowercase letters, digits and “-”, starting with a letter");
  await dialog.getByRole("textbox", { name: "Name" }).fill("e2e-api");
  await expect(dialog).toContainText("connections/e2e-api.connection.yaml already exists");
  await dialog.getByRole("textbox", { name: "Name" }).fill("e2e-new");
  await expect(dialog).toContainText("Creates connections/e2e-new.connection.yaml");
  await expect(dialog.getByRole("button", { name: "Create" })).toBeDisabled(); // no type yet
  await dialog.getByRole("radio", { name: /SQLite/ }).click();
  await dialog.getByRole("button", { name: "Create" }).click();
  try {
    await expect(page.getByTestId("connection-form").getByRole("heading", { name: "e2e-new" })).toBeVisible();
    expect(await (await request.get("/api/v1/files/connections/e2e-new.connection.yaml")).text()).toBe(
      'kind: Connection\napiVersion: runnel/v1\ntype: sqlite\nwith:\n  path: "out/e2e-new.db"\n',
    );
    await expect(page.getByRole("tree").getByRole("treeitem", { name: "e2e-new.connection.yaml" })).toContainText("sqlite");
  } finally {
    await request.delete("/api/v1/files/connections/e2e-new.connection.yaml", { headers: { "If-Match": "*" } });
  }
});

// The explorer shows the type of a connection beside its name: it follows the saved file,
// without reloading the page.
test("the explorer follows the saved type of a connection", async ({ page, request }) => {
  const path = "connections/e2e-kind.connection.yaml";
  const text = "kind: Connection\napiVersion: runnel/v1\ntype: ftps\nwith:\n  host: files.example.com\n  user: u\n";
  expect((await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data: text })).ok()).toBe(true);
  try {
    await page.goto("/");
    const row = page.locator(`[data-row="${path}"]`);
    await expect(row).toContainText("ftps");
    await row.click();
    await page.getByRole("button", { name: "YAML", exact: true }).click();
    await fillCode(page.getByTestId("yaml-editor").locator(".cm-content"), text.replace("type: ftps", "type: sftp"));
    await page.keyboard.press("Control+s");
    await expect(page.getByRole("tab", { name: /e2e-kind\.connection\.yaml/ })).not.toHaveAttribute("data-dirty");
    await expect(row).toContainText("sftp");
  } finally {
    await request.delete(`/api/v1/files/${path}`, { headers: { "If-Match": "*" } });
  }
});
