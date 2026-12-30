import { expect, test, type Locator, type Page } from "@playwright/test";
import { clipboardText } from "./editor";

// "Try it" in the larger expression editor (E25b, mockup design/mockups/e25-expressions.html):
// the data of the last run started in the editor with the values the expression reads, own
// data, the result with its type and parts, errors at their position, secrets, the state
// without a run and the remembered open state. Against a copy of examples/hello with a key
// for the local secret store (e2e/serve-copy.mjs).
test.use({ baseURL: "http://127.0.0.1:7392" });
test.describe.configure({ mode: "serial" });

const path = "workflows/try.workflow.yaml";
const workflow = `kind: Workflow
apiVersion: runnel/v1
description: try
parameters:
  - name: DRY_RUN
    type: bool
    default: "false"
actions:
  - id: start
    type: core.start
  - id: fetch
    type: core.script
    with:
      params:
        key: \${secret:e2e-try-key}
      script: |
        return {
          count: 3,
          auth: { token: params.key },
          customer: { name: "Anna" },
          items: [
            { id: 1, customer: { name: "Anna" }, total: 9.5 },
            { id: 2, customer: { name: "Ben" }, total: 2 },
            { id: 3, customer: { name: "Cleo" }, total: 4.25 },
          ],
        };
  - id: save
    type: core.script
    with:
      script: |
        return { succeeded: 3, failed: 0 };
  - id: notify
    type: core.log
    with:
      message: "{{ results.save.output.succeeded }} of {{ len(results.fetch.output.items) }} orders imported"
  - id: upload
    type: core.log
    with:
      message: "count={{ len(results.fetch.output.items) }}"
links:
  - { from: start, to: fetch }
  - { from: fetch, to: save, when: "{{ result.output.count > 0 && !params.DRY_RUN }}" }
  - { from: save, to: notify }
  - { from: save, to: upload }
layout:
  start: { x: 40, y: 80 }
  fetch: { x: 260, y: 80 }
  save: { x: 480, y: 80 }
  notify: { x: 700, y: 20 }
  upload: { x: 700, y: 160 }
`;

test.beforeAll(async ({ request }) => {
  expect((await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data: workflow })).ok()).toBe(true);
  expect((await request.put("/api/v1/secrets/e2e-try-key", { data: { value: "s3cr3t-value" } })).ok()).toBe(true);
});

const panel = (page: Page) => page.getByRole("region", { name: "Properties" });

async function open(page: Page) {
  await page.goto("/");
  await page.getByRole("tree").getByText("try.workflow.yaml", { exact: true }).click();
  await expect(page.getByTestId("node-notify")).toBeVisible();
}

/** Runs the workflow and waits for its end; the first run of a page asks for the parameters. */
async function run(page: Page) {
  await page.getByRole("button", { name: "Run", exact: true }).click();
  // Waits for this run: the status can still show the run of an earlier test on the same server.
  const started = page.waitForResponse((r) => r.request().method() === "POST" && r.url().endsWith("/api/v1/runs"));
  await page.getByRole("dialog", { name: "Run try.workflow.yaml" }).getByRole("button", { name: "Run" }).click();
  const { id } = (await (await started).json()) as { id: string };
  await expect(page.locator(`[data-tip="${id}"]`)).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId("log-status")).toContainText("✔ Succeeded", { timeout: 10_000 });
}

/** Opens the larger editor of the message of an action. */
async function editMessage(page: Page, id: string): Promise<Locator> {
  await page.getByTestId(`node-${id}`).click();
  await panel(page).locator('[data-field="with.message"]').getByRole("button", { name: "Open the larger editor" }).click();
  return page.getByRole("dialog", { name: "Edit Message" });
}

/** A row of a tree by the path of its value. */
const item = (tree: Locator, path: string) => tree.locator(`[role="treeitem"][data-tip="${path}"]`);
const editor = (dialog: Locator) => dialog.getByTestId("expression-dialog-editor").getByRole("textbox");

/** Replaces the text of the expression as typed. */
async function retype(page: Page, dialog: Locator, text: string) {
  await editor(dialog).click();
  await page.keyboard.press("Control+a");
  await page.keyboard.insertText(text);
}

test("shows the state without a run, and runs from there", async ({ page }) => {
  await open(page);
  const dialog = await editMessage(page, "notify");
  const tryIt = dialog.getByTestId("try");
  await expect(tryIt.getByRole("button", { name: "Try it" })).toHaveAttribute("aria-expanded", "true");
  await expect(tryIt.getByRole("button", { name: "Last run", exact: true })).toHaveAttribute("aria-pressed", "true");
  await expect(tryIt.getByRole("button", { name: "Preview" })).toBeDisabled();
  const empty = dialog.getByTestId("try-empty");
  await expect(empty).toContainText("No data of a run yet");
  await expect(empty).toContainText("Only the last run started in the editor keeps data");
  await expect(dialog.getByTestId("expression-dialog-status")).toHaveText("✔ No problems · result is text");

  // Run (F5) starts the run; the dialog stays, and the data of the run comes in.
  await empty.getByRole("button", { name: /Run/ }).click();
  await page.getByRole("dialog", { name: "Run try.workflow.yaml" }).getByRole("button", { name: "Run" }).click();
  await expect(dialog.getByTestId("try-value")).toHaveText("3 of 3 orders imported", { timeout: 10_000 });
  await expect(dialog.getByTestId("try-run")).toContainText(/Run [0-9A-Z]{12}/);
});

test("evaluates with the data of the last run: value, parts and the values used", async ({ page }) => {
  await open(page);
  await run(page);
  const dialog = await editMessage(page, "notify");
  const result = dialog.getByTestId("try-result");
  await expect(dialog.getByTestId("try-value")).toHaveText("3 of 3 orders imported");
  await expect(result).toContainText("text");
  await expect(result).toContainText("22 characters · text around {{ }} makes the result a text");

  // The parts as on the card of a link: code, value and type, paths below.
  const parts = dialog.getByTestId("try-parts");
  await expect(parts).toContainText("results.save.output.succeeded");
  await expect(parts).toContainText("len(results.fetch.output.items)");
  await expect(parts).toContainText("3 entries");

  // The test data: only the steps that ran before notify, the values read are marked.
  const data = dialog.getByTestId("try-data");
  await expect(item(data, "results.fetch")).toBeVisible();
  await expect(item(data, "results.notify")).toHaveCount(0);
  await expect(item(data, "results.save.output.succeeded")).toHaveAttribute("data-used", "true");
  await expect(item(data, "results.fetch.output.items")).toHaveAttribute("data-used", "true");
  await expect(item(data, "results.fetch.output.count")).not.toHaveAttribute("data-used");
  // The secret in the output of the run is masked.
  await item(data, "results.fetch.output.auth").click();
  await expect(item(data, "results.fetch.output.auth.token")).toContainText("***");
  await expect(dialog).not.toContainText("s3cr3t-value");

  // The line between data and result can be moved (E27); each side keeps 240 px.
  const split = dialog.getByRole("separator", { name: "Resize input and output" });
  await expect(split).toHaveAttribute("aria-valuenow", "380");
  await split.focus();
  await page.keyboard.press("Home");
  await expect(split).toHaveAttribute("aria-valuenow", "240");
  await split.dblclick();
  await expect(split).toHaveAttribute("aria-valuenow", "380");

  // Typing evaluates again after a pause; the marks follow.
  await retype(page, dialog, "{{ results.fetch.output.count * 2 }}");
  await expect(dialog.getByTestId("try-value")).toHaveText("6");
  await expect(result).toContainText("integer");
  await expect(item(data, "results.fetch.output.count")).toHaveAttribute("data-used", "true");
  await expect(item(data, "results.save.output.succeeded")).not.toHaveAttribute("data-used");

  // Copy copies the value; Cancel leaves the field unchanged.
  await result.getByRole("button", { name: "Copy" }).click();
  await expect.poll(() => clipboardText(page)).toBe("6");
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(panel(page).locator('[data-field="with.message"]').getByRole("textbox")).toContainText("orders imported");
});

test("inserts the path of a value of the test data at the cursor", async ({ page }) => {
  await open(page);
  await run(page);
  const dialog = await editMessage(page, "notify");
  await retype(page, dialog, "{{ results.fetch.output.items }} ");
  const data = dialog.getByTestId("try-data");
  await item(data, "results.fetch.output.customer").click(); // opens it
  await expect(editor(dialog)).toHaveText("{{ results.fetch.output.items }} ");

  // Outside of an expression with {{ }}, inside of it the path alone; Ctrl+Z takes it back.
  await item(data, "results.fetch.output.customer.name").click();
  await expect(editor(dialog)).toHaveText("{{ results.fetch.output.items }} {{ results.fetch.output.customer.name }}");
  await expect(editor(dialog)).toBeFocused();
  await page.keyboard.type(" + ");
  await item(data, "results.fetch.output.count").click();
  await expect(editor(dialog)).toHaveText("{{ results.fetch.output.items }} {{ results.fetch.output.customer.name + results.fetch.output.count }}");
  await page.keyboard.press("Control+z");
  await expect(editor(dialog)).not.toContainText("output.count");

  // Lists and objects open on a click; their button inserts them, without opening or closing.
  await retype(page, dialog, "{{ len(");
  const items = item(data, "results.fetch.output.items");
  const expanded = await items.getAttribute("aria-expanded");
  await items.hover();
  await items.getByRole("button", { name: "Insert" }).click();
  await expect(items).toHaveAttribute("aria-expanded", expanded!);
  await page.keyboard.type(") }}");
  await expect(editor(dialog)).toHaveText("{{ len(results.fetch.output.items) }}");
  await expect(dialog.getByTestId("try-value")).toHaveText("3");

  // The tree of a result inserts nothing: its paths are not those of the expression.
  await retype(page, dialog, "{{ results.fetch.output.customer }}");
  await expect(dialog.getByRole("tree", { name: "Result" })).toBeVisible();
  await expect(dialog.getByRole("tree", { name: "Result" }).getByRole("button", { name: "Insert" })).toHaveCount(0);
});

test("shows a runtime error at its position with a suggestion", async ({ page }) => {
  await open(page);
  await run(page);
  const dialog = await editMessage(page, "notify");
  await retype(page, dialog, "{{ results.fetch.output.custmer.name }} and {{ len(results.fetch.output.items) - 1 }} more");
  const error = dialog.getByTestId("try-error");
  await expect(error).toContainText("Error at line 1, column 25:");
  await expect(error).toContainText("cannot read name of nothing – results.fetch.output.custmer is empty");
  await expect(error).toContainText("The value has no key custmer; its keys are auth, count, customer, items.");
  await expect(dialog.locator(".rx-error")).toHaveText("custmer");
  await expect(dialog.getByTestId("try-parts")).toContainText("len(results.fetch.output.items) - 1");
  await expect(dialog.getByTestId("try-result")).toContainText("With this data the run would fail at notify with the same error.");
  await expect(dialog.getByTestId("expression-dialog-status")).toContainText("✖ Fails with the data of the last run");
  // The value the missing key was looked up in is marked.
  await expect(item(dialog.getByTestId("try-data"), "results.fetch.output")).toHaveAttribute("data-used", "true");

  await error.getByRole("button", { name: "Replace with customer" }).click();
  await expect(editor(dialog)).toHaveText("{{ results.fetch.output.customer.name }} and {{ len(results.fetch.output.items) - 1 }} more");
  await expect(dialog.getByTestId("try-value")).toHaveText("Anna and 2 more");
  await expect(dialog.locator(".rx-error")).toHaveCount(0);
});

test("shows a syntax error with the bracket that is not closed", async ({ page }) => {
  await open(page);
  await run(page);
  const dialog = await editMessage(page, "notify");
  await retype(page, dialog, "Orders {{ formatDate(addDays(run.startedAt, 1), 'dd.MM.yyyy' }}");
  const error = dialog.getByTestId("try-error");
  await expect(error).toContainText("Syntax error at line 1");
  await expect(error).toContainText("missing ) – formatDate( at column 11 is not closed. Add ) before }}.");
  await expect(dialog.getByTestId("try-result")).toContainText("No value: the expression cannot be read.");
  await expect(dialog.getByTestId("try-parts")).toHaveCount(0);
  await expect(dialog.locator(".rx-error")).toHaveText("}}");
  await expect(dialog.locator(".rx-bracket")).toHaveText("formatDate(");
  await expect(dialog.getByTestId("expression-dialog-status")).toContainText("✖ Cannot be read");
});

test("masks secrets and shows the text after variables", async ({ page }) => {
  await open(page);
  await run(page);
  const dialog = await editMessage(page, "upload");
  // Typed only in the editor: a message must not hold a secret, but trying it is safe.
  await retype(page, dialog, "token=${secret:e2e-try-key}&count={{ len(results.fetch.output.items) }}");
  await expect(dialog.getByTestId("try-value")).toHaveText("token=***&count=3");
  await expect(dialog.getByTestId("after-variables")).toHaveText("After variablestoken=***&count={{ len(results.fetch.output.items) }}");
  await expect(dialog.getByTestId("try-secret")).toContainText("is never resolved when trying: it shows as ***");
  await expect(dialog).not.toContainText("s3cr3t-value");
});

test("evaluates a link condition with own data, kept in the tab", async ({ page }) => {
  await open(page);
  await run(page);
  await page.getByTestId("link-1").click();
  await page.keyboard.press("Escape");
  await panel(page).getByTestId("link-expression").getByRole("button", { name: "Open the larger editor" }).click();
  const dialog = page.getByRole("dialog", { name: "Edit Expression" });
  const tryIt = dialog.getByTestId("try");
  const value = dialog.getByTestId("try-value");
  await expect(value).toHaveText("true");
  await expect(dialog.getByTestId("try-result")).toContainText("the link would be followed");

  // Own data starts with the parameters and the fields of result.
  await tryIt.getByRole("button", { name: "Own data", exact: true }).click();
  const own = dialog.getByTestId("try-own").getByRole("textbox");
  await expect(own).toContainText('"DRY_RUN": false');
  await expect(own).toContainText('"result"');
  await expect(value).toHaveText("false"); // result.output has no count
  await expect(dialog.getByTestId("try-result")).toContainText("the link would not be followed");

  // Changing a value changes the result.
  await own.click();
  await page.keyboard.press("Control+a");
  // In Firefox, text inserted over the whole selection only deletes it; first Delete, then insert.
  await page.keyboard.press("Delete");
  await page.keyboard.insertText('{"params": {"DRY_RUN": false}, "result": {"output": {"count": 12}}}');
  await expect(value).toHaveText("true");
  const parts = dialog.getByTestId("try-parts");
  await expect(parts).toContainText("result.output.count > 0");
  await expect(parts).toContainText("12");

  // Invalid JSON is marked; the result stays at the last valid data.
  await page.keyboard.press("End");
  await page.keyboard.type(",");
  await expect(dialog.getByTestId("try-own-status")).toContainText("Invalid JSON");
  await expect(dialog.getByTestId("try-own")).toHaveAttribute("data-invalid", "true");
  await expect(value).toHaveText("true");
  await page.keyboard.press("Backspace");
  await expect(dialog.getByTestId("try-own-status")).not.toContainText("Invalid JSON");

  // Kept in the tab: the dialog opened again shows the own data. The data of the run comes late,
  // after the switch to own data, and still loads for "From last run" (#802).
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await page.route("**/api/v1/expressions/eval", async (route) => {
    if (route.request().postDataJSON()?.includeContext) await new Promise((r) => setTimeout(r, 1000));
    await route.continue().catch(() => {});
  });
  await panel(page).getByTestId("link-expression").getByRole("button", { name: "Open the larger editor" }).click();
  await tryIt.getByRole("button", { name: "Own data", exact: true }).click();
  await expect(tryIt.getByRole("button", { name: "From last run" })).toBeEnabled();
  await page.unroute("**/api/v1/expressions/eval");
  await expect(own).toContainText('"count": 12');
  expect(await page.evaluate(() => Object.keys(sessionStorage).filter((k) => k.startsWith("runnel.try:")).length)).toBe(1);
  expect(await page.evaluate(() => Object.keys(localStorage).filter((k) => k.startsWith("runnel.try:")).length)).toBe(0);

  // Reset fills it again; "From last run" copies the data of the run.
  await tryIt.getByRole("button", { name: "Reset" }).click();
  await expect(own).not.toContainText('"count": 12');
  await expect(value).toHaveText("false");
  await tryIt.getByRole("button", { name: "From last run" }).click();
  await expect(own).toContainText('"count": 3');
  await expect(value).toHaveText("true");

  // "Edit as own data" under the tree does the same from Last run.
  await tryIt.getByRole("button", { name: "Last run", exact: true }).click();
  await tryIt.getByRole("button", { name: "Edit as own data" }).click();
  await expect(tryIt.getByRole("button", { name: "Own data", exact: true })).toHaveAttribute("aria-pressed", "true");
  await expect(own).toContainText('"workflow": "try"');
});

test("remembers when Try it is closed", async ({ page }) => {
  await open(page);
  let dialog = await editMessage(page, "notify");
  await dialog.getByRole("button", { name: "Try it" }).click();
  await expect(dialog.getByRole("button", { name: "Try it" })).toHaveAttribute("aria-expanded", "false");
  await expect(dialog.getByTestId("try-empty")).toHaveCount(0);
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await open(page);
  dialog = await editMessage(page, "notify");
  await expect(dialog.getByRole("button", { name: "Try it" })).toHaveAttribute("aria-expanded", "false");
  await dialog.getByRole("button", { name: "Try it" }).click();
  await expect(dialog.getByRole("button", { name: "Try it" })).toHaveAttribute("aria-expanded", "true");
});
