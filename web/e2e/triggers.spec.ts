import type { Page } from "@playwright/test";
import { expect, test } from "./copy";
import { choose, editorText, expectChosen, fillCode, optionsOf } from "./editor";

// The form of a trigger (mockup E20, E20a): type as cards, fields of the type, the
// schedule in words, the workflow or pipeline it starts by name (ADR 0032), environment and
// parameters, Run (E48). Against the
// server on a temporary copy of examples/hello (e2e/copy.ts, one per worker).
test.describe.configure({ mode: "serial" });

const files: Record<string, string> = {
  "triggers/e2e-nightly.trigger.yaml": `# Greets at night.
kind: Trigger
apiVersion: runnel/v1
description: e2e-nightly
type: cron
workflow: hello
enabled: false
with:
  schedule: "0 2 * * 1-5"   # weekdays
  timezone: Europe/Berlin
  overlap: skip
`,
  "triggers/e2e-hook.trigger.yaml": `kind: Trigger
apiVersion: runnel/v1
description: e2e-hook
type: http
workflow: hello
enabled: false
with:
  method: POST
  path: /e2e/{GREETING}
  auth: none
`,
  "pipelines/e2e-trigger-rows.pipeline.yaml": `kind: Pipeline
apiVersion: runnel/v1
transforms:
  - { id: rows, type: core.generate-rows, with: { count: 1 } }
`,
  "triggers/e2e-signed.trigger.yaml": `kind: Trigger
apiVersion: runnel/v1
description: e2e-signed
type: http
workflow: hello
enabled: false
with:
  method: POST
  path: /e2e-signed
  auth:
    hmac:
      secret: \${env:PATH}   # a variable the server has, so that the secret is "set"
      header: X-Hub-Signature-256
      prefix: "sha256="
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

const open = async (page: Page, name: string) => {
  await page.goto("/");
  await page.getByRole("tree").getByText(name, { exact: true }).click();
  return page.getByTestId("trigger-form");
};
const yaml = async (page: Page) => {
  await page.getByRole("button", { name: "YAML", exact: true }).click();
  const text = await editorText(page);
  await page.getByRole("button", { name: "Form", exact: true }).click();
  return text;
};

test("shows a schedule in words and changes the type with undo", async ({ page }) => {
  const form = await open(page, "e2e-nightly.trigger.yaml");
  await expect(form.getByRole("heading", { name: "e2e-nightly" })).toBeVisible();
  await expect(form).toContainText("Trigger · Schedule");
  // The explorer shows the type of the triggers the server runs.
  await expect(page.getByRole("tree").getByRole("treeitem", { name: "morning.trigger.yaml" })).toContainText("cron");
  await expect(form.getByRole("radio", { name: /Schedule/ })).toHaveAttribute("aria-checked", "true");
  await expect(form.getByTestId("schedule-reading")).toContainText("At 02:00, Monday to Friday");
  await expect(form.getByTestId("schedule-reading").locator("li")).toHaveCount(3);
  await expect(form.getByTestId("trigger-state")).toContainText("Disabled: starts no runs");

  // Another type removes the fields of the old one; Undo brings them back.
  await form.getByRole("radio", { name: /Interval/ }).click();
  await expect(form.getByRole("status")).toContainText("Type changed to interval: schedule, timezone were removed.");
  await expect(form.locator('[data-field="with.every"]')).toBeVisible();
  await expect(form.locator('[data-field="with.schedule"]')).toHaveCount(0);
  await form.getByRole("button", { name: "Undo" }).click();
  await expect(form.getByTestId("schedule-reading")).toContainText("At 02:00, Monday to Friday");
  expect(await yaml(page)).toBe(files["triggers/e2e-nightly.trigger.yaml"]);
  // Only the lines concerned change; overlap stays.
  await form.getByRole("radio", { name: /Interval/ }).click();
  await expect(form.locator('[data-field="with.every"]')).toBeVisible();
  expect(await yaml(page)).toBe(files["triggers/e2e-nightly.trigger.yaml"].replace("type: cron", "type: interval").replace(/  schedule.*\n  timezone.*\n/, ""));
  await page.keyboard.press("Control+z");
  await expect(form.getByTestId("schedule-reading")).toContainText("At 02:00, Monday to Friday");

  // A change of the schedule writes its line only; the reading follows.
  const schedule = form.locator('[data-field="with.schedule"]').getByRole("textbox");
  await fillCode(schedule, "30 6 * * *");
  await schedule.press("Tab");
  await expect(form.getByTestId("schedule-reading")).toContainText("At 06:30, every day");
  expect(await yaml(page)).toContain('  schedule: 30 6 * * *   # weekdays\n');
});

test("sets enabled, environment and the parameters of the target", async ({ page }) => {
  const form = await open(page, "e2e-nightly.trigger.yaml");
  await form.getByRole("switch", { name: "Enabled" }).click();
  await expect(form.getByRole("switch", { name: "Enabled" })).toHaveAttribute("aria-checked", "true");
  await choose(form.locator('[data-field="environment"]').getByRole("combobox"), "prod");
  // The parameters of hello.workflow.yaml with their type and default.
  const greeting = form.locator('[data-param="GREETING"]');
  await expect(greeting).toContainText("default Hello");
  await greeting.getByRole("textbox").fill("Moin");
  await greeting.getByRole("textbox").press("Tab");
  await expect.poll(() => yaml(page)).toContain("workflow: hello\nenvironment: prod\nparams:\n  GREETING: Moin\nwith:\n");
  expect(await yaml(page)).not.toContain("enabled:");
  await expect(form.getByTestId("trigger-state")).toContainText("Next run after saving");
});

// The trigger names what it starts (ADR 0032): a choice of the workflows and pipelines of
// the project by name, with their folder; one replaces the other.
test("chooses the workflow or pipeline it starts by name", async ({ page }) => {
  const form = await open(page, "e2e-nightly.trigger.yaml");
  const starts = form.locator('[data-field="workflow"]').getByRole("combobox");
  await expectChosen(starts, "workflow:hello");
  await expect(starts).toHaveText("hello");
  const offered = await optionsOf(starts);
  expect(offered).toContain("hello workflows/");
  expect(offered).toContain("e2e-trigger-rows pipelines/");
  await choose(starts, "pipeline:e2e-trigger-rows");
  await expect.poll(() => yaml(page)).toContain("\npipeline: e2e-trigger-rows\n");
  expect(await yaml(page)).not.toContain("workflow:");
  await expect(form).toContainText("Trigger · Schedule");
  await expect(form).toContainText("The target has no parameters.");
  // Open goes to the file of the chosen name.
  await form.getByRole("button", { name: "Open", exact: true }).click();
  await expect(page.getByRole("tab", { name: /e2e-trigger-rows\.pipeline\.yaml/ })).toHaveAttribute("aria-selected", "true");
});

// One head for all forms (E55b): name, kind and type, then the description as a field; the
// list of the targets is grouped, and the keyboard alone is enough.
test("the head, the description and the groups of the targets", async ({ page }) => {
  const form = await open(page, "e2e-nightly.trigger.yaml");
  await expect(form.getByRole("heading", { name: "e2e-nightly" })).toBeVisible();
  const description = form.getByRole("textbox", { name: "Description" });
  await description.fill("Runs at night");
  await description.press("Enter");
  await expect.poll(() => yaml(page)).toContain("description: Runs at night\n");
  await description.fill("");
  await description.press("Tab");
  await expect.poll(() => yaml(page)).not.toContain("description:");

  const starts = form.locator('[data-field="workflow"]').getByRole("combobox");
  await starts.focus();
  await page.keyboard.press("Enter");
  const list = page.getByRole("listbox", { name: "Starts" });
  await expect(list.getByText("Workflows", { exact: true })).toBeVisible();
  await expect(list.getByText("Pipelines", { exact: true })).toBeVisible();
  await page.keyboard.type("trigger-rows");
  await expect(list.getByRole("option")).toHaveCount(1);
  await page.keyboard.press("Enter");
  await expect(starts).toBeFocused();
  await expect.poll(() => yaml(page)).toContain("\npipeline: e2e-trigger-rows\n");
});

test("keeps an unknown name selectable with its problem", async ({ page, request }) => {
  const path = "triggers/e2e-nightly.trigger.yaml";
  await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data: files[path].replace("workflow: hello", "workflow: nope") });
  const form = await open(page, "e2e-nightly.trigger.yaml");
  const field = form.locator('[data-field="workflow"]');
  await expect(field.getByRole("combobox")).toHaveText("nope (not found)");
  await expect(field.getByRole("alert")).toContainText("nope");
  await choose(field.getByRole("combobox"), "workflow:hello");
  await expect.poll(() => yaml(page)).toContain("\nworkflow: hello\n");
});

test("shows the address of an HTTP trigger and its sign-in", async ({ page }) => {
  const form = await open(page, "e2e-hook.trigger.yaml");
  await expect(form).toContainText("Trigger · HTTP call");
  await expect(form.getByTestId("trigger-address")).toContainText("POST");
  await expect(form.getByTestId("trigger-address")).toContainText("/e2e/{GREETING}");
  // GREETING comes from the path.
  await expect(form.locator('[data-param="GREETING"]')).toContainText("from the path");
  const signIn = form.getByRole("region", { name: "Sign-in" });
  await choose(signIn.locator('[data-field="with.auth"]').getByRole("combobox"), "token");
  await expect(signIn.locator('[data-field="with.auth.token"]').getByTestId("secret")).toContainText("${secret:e2e-hook-token}");
  await expect.poll(() => yaml(page)).toContain("  auth:\n    token: ${secret:e2e-hook-token}\n");
});

test("keeps the signature (hmac) when other fields change and shows its fields", async ({ page, request }) => {
  const form = await open(page, "e2e-signed.trigger.yaml");
  const signIn = form.getByRole("region", { name: "Sign-in" });
  await expectChosen(signIn.locator('[data-field="with.auth"]').getByRole("combobox"), "hmac");
  await expect(signIn.locator('[data-field="with.auth.hmac.header"]').getByRole("textbox")).toHaveValue("X-Hub-Signature-256");
  await expect(signIn.locator('[data-field="with.auth.hmac.prefix"]').getByRole("textbox")).toHaveValue("sha256=");
  await expect(signIn.locator('[data-field="with.auth.hmac.algorithm"]').getByRole("combobox")).toHaveText("sha256");
  // The link to the examples opens the cookbook of the website in the browser.
  const link = signIn.getByRole("link", { name: "Examples for GitHub, Shopify, Stripe and Slack" });
  await expect(link).toHaveAttribute("href", "https://runnelhq.github.io/handbuch/kochbuch-webhook-github.html?lang=en");
  await expect(link).toHaveAttribute("target", "_blank");
  await expect(signIn.getByTestId("caller-sends")).toContainText("X-Hub-Signature-256: sha256=<HMAC-SHA256 of the body, hex>");
  // The reference lists the fields of auth.hmac with their short texts.
  const hmacGroup = page.getByRole("group", { name: "auth.hmac" });
  await expect(hmacGroup.getByTestId("field-with.auth.hmac.header")).toContainText("line 13");
  await expect(hmacGroup.getByTestId("field-with.auth.hmac.algorithm")).toContainText(/sha256 \(default\) or sha512/i);

  await form.getByRole("switch", { name: "Enabled" }).click();
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByRole("button", { name: "Save", exact: true })).toBeDisabled();
  const saved = await (await request.get("/api/v1/files/triggers/e2e-signed.trigger.yaml")).text();
  expect(saved).not.toContain("enabled:");
  expect(saved).toContain('  auth:\n    hmac:\n      secret: ${env:PATH}   # a variable the server has, so that the secret is "set"\n      header: X-Hub-Signature-256\n      prefix: "sha256="\n');
});

test("changes a token to a signature with undo and fills it in like GitHub", async ({ page, request }) => {
  const form = await open(page, "e2e-hook.trigger.yaml");
  const signIn = form.getByRole("region", { name: "Sign-in" });
  const choice = signIn.locator('[data-field="with.auth"]').getByRole("combobox");
  await choose(choice, "token");
  await expect.poll(() => yaml(page)).toContain("  auth:\n    token: ${secret:e2e-hook-token}\n");

  // The signature replaces the whole block; the token goes, a secret of its own is proposed.
  expect(await optionsOf(choice)).toContain("Signature (HMAC) the caller signs the body with a shared secret");
  await choose(choice, "hmac");
  await expect(signIn.getByRole("status")).toContainText("Sign-in changed to signature: token was removed.");
  await expect(signIn.locator('[data-field="with.auth.hmac.secret"]').getByTestId("secret")).toContainText("${secret:e2e-hook-hmac}");
  await expect(signIn.locator('[data-field="with.auth.hmac.header"]').getByRole("textbox")).toBeFocused();
  // The message of validate stands at the field of its path.
  await expect(signIn.locator('[data-field="with.auth.hmac.header"]').getByRole("alert")).toContainText('missing required field "header"');
  await signIn.getByRole("button", { name: "Undo" }).click();
  await expectChosen(choice, "token");
  expect(await yaml(page)).toContain("  auth:\n    token: ${secret:e2e-hook-token}\n");

  await choose(choice, "hmac");
  await expect(signIn.getByRole("status")).toContainText("token was removed");
  expect(await yaml(page)).toContain("  auth:\n    hmac:\n      secret: ${secret:e2e-hook-hmac}\n");
  const header = signIn.locator('[data-field="with.auth.hmac.header"]').getByRole("textbox");
  await header.fill("X-Hub-Signature-256");
  await header.press("Tab");
  const prefix = signIn.locator('[data-field="with.auth.hmac.prefix"]').getByRole("textbox");
  await prefix.fill("sha256=");
  await prefix.press("Tab");
  await expect(signIn.locator('[data-field="with.auth.hmac.header"]').getByRole("alert")).toHaveCount(0);
  // The secret has no value yet: the header the caller sends shows once it is correct.
  await expect(signIn.locator('[data-field="with.auth.hmac.secret"]').getByRole("alert")).toContainText('secret "e2e-hook-hmac" is not set');
  await expect(signIn.getByTestId("caller-sends")).toContainText("Shown when the fields marked ✖ are correct.");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByRole("button", { name: "Save", exact: true })).toBeDisabled();
  const saved = await (await request.get("/api/v1/files/triggers/e2e-hook.trigger.yaml")).text();
  expect(saved).toContain('  auth:\n    hmac:\n      secret: ${secret:e2e-hook-hmac}\n      header: X-Hub-Signature-256\n      prefix: sha256=\n');
});

test("signs the time too and shows the messages at their fields", async ({ page }) => {
  const form = await open(page, "e2e-signed.trigger.yaml");
  const signIn = form.getByRole("region", { name: "Sign-in" });
  const time = signIn.getByRole("checkbox", { name: /The time is signed too/ });
  // The boxes show the file: ticked once the change is written.
  await time.click();
  await expect(time).toBeChecked();
  await expect.poll(() => yaml(page)).toContain('      prefix: "sha256="\n      payload: "{timestamp}.{body}"\n      timestamp:\n        header: ""\n');
  await expect(signIn.locator('[data-field="with.auth.hmac.payload"]').getByRole("textbox")).toHaveValue("{timestamp}.{body}");
  // The time in the signature header needs a list of values.
  await expect(signIn.getByRole("radio", { name: "In the signature header, key" })).toBeDisabled();
  await expect(signIn.getByPlaceholder("needs a list of values")).toBeDisabled();
  const own = signIn.locator('[data-field="with.auth.hmac.timestamp.header"]');
  await expect(own.getByRole("alert")).toContainText('invalid header name ""');
  await own.getByPlaceholder("e.g. X-Request-Timestamp").fill("X-Request-Timestamp");
  await own.getByPlaceholder("e.g. X-Request-Timestamp").press("Tab");
  const maxAge = signIn.locator('[data-field="with.auth.hmac.timestamp.maxAge"]').getByRole("textbox");
  await maxAge.fill("2h");
  await maxAge.press("Tab");
  await expect(signIn.locator('[data-field="with.auth.hmac.timestamp.maxAge"]').getByRole("alert")).toContainText("maxAge must be more than 0 and at most 1h");
  await expect(signIn.getByTestId("caller-sends")).toContainText("Shown when the fields marked ✖ are correct.");
  await maxAge.fill("");
  await maxAge.press("Tab");
  await expect(signIn.getByTestId("caller-sends")).toContainText("Refused with 401 when the signature does not match or the time is more than 5 minutes off the clock of the server.");

  // A list of values: the key of the signature and the time as a key in the same header.
  await signIn.getByRole("checkbox", { name: /The header holds a list of values/ }).check();
  const key = signIn.locator('[data-field="with.auth.hmac.key"]').getByRole("textbox");
  await key.fill("v1");
  await key.press("Tab");
  await signIn.getByRole("radio", { name: "In the signature header, key" }).click();
  await expect(signIn.getByRole("radio", { name: "In the signature header, key" })).toBeChecked();
  const tsKey = own.getByRole("textbox").nth(1);
  await tsKey.fill("t");
  await tsKey.press("Tab");
  await expect.poll(() => yaml(page)).toContain('      timestamp:\n        key: t\n      key: v1\n');
  await expect(signIn.getByTestId("caller-sends")).toContainText("X-Hub-Signature-256: t=<Unix seconds>,v1=sha256=<HMAC-SHA256 of “t.body”, hex>");

  // Unticked, timestamp and payload go.
  await time.click();
  await expect(time).not.toBeChecked();
  await expect.poll(() => yaml(page)).not.toContain("timestamp");
  expect(await yaml(page)).not.toContain("payload");
});

test("runs the target of the saved trigger now", async ({ page }) => {
  await open(page, "e2e-nightly.trigger.yaml");
  // Run like a workflow, without the arrow for other values (mockup E48).
  const run = page.getByRole("button", { name: "Run", exact: true });
  await expect(run).toHaveAttribute("data-tip", "Run: starts the target with the environment and parameters of the trigger");
  await expect(page.getByRole("button", { name: "Run with other values" })).toHaveCount(0);
  await run.click();
  const started = page.getByRole("status").filter({ hasText: "Started a run of hello.workflow.yaml" });
  await expect(started).toBeVisible();
  // F5 does the same.
  await expect(started).toHaveCount(0, { timeout: 10_000 });
  await page.keyboard.press("F5");
  await expect(started).toBeVisible();
});
