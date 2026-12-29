import type { Page } from "@playwright/test";
import { expect, test } from "./copy";
import { editorText, fillCode } from "./editor";

// Mail triggers in the editor (S102b, ADR 0037): the type in the form with its fields, retry
// and moveTo, problems at their field, the type among the others and "New → Trigger". The
// triggers are disabled, so no mailbox is needed. Against the server on a temporary copy of
// examples/hello (e2e/copy.ts, one per worker).
test.describe.configure({ mode: "serial" });

const trigger = "triggers/e2e-mail.trigger.yaml";
const created = "triggers/e2e-mail-new.trigger.yaml";
const text = `kind: Trigger
apiVersion: runnel/v1
type: mail
workflow: e2e-mail-target
enabled: false
params:
  MAIL: "{{ trigger?.mail?.id }}"
with:
  connection: e2e-box
  moveTo: INBOX/Done
`;
const files: Record<string, string> = {
  "connections/e2e-box.connection.yaml": "kind: Connection\napiVersion: runnel/v1\ntype: imap\nwith:\n  host: 127.0.0.1\n  user: a\n  password: ${secret:env/E2E_BOX}\n",
  "workflows/e2e-mail-target.workflow.yaml": `kind: Workflow
apiVersion: runnel/v1
parameters:
  - { name: MAIL, type: string, required: true }
actions:
  - { id: start, type: core.start }
  - { id: log, type: core.log, with: { message: "\${MAIL}" } }
links:
  - { from: start, to: log }
`,
  [trigger]: text,
};

test.beforeEach(async ({ request }) => {
  for (const [path, data] of Object.entries(files)) expect((await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data })).ok()).toBe(true);
});
test.afterAll(async ({ request }) => {
  for (const path of [...Object.keys(files), created]) await request.delete(`/api/v1/files/${path}`, { headers: { "If-Match": "*" } });
});

const open = async (page: Page) => {
  await page.goto("/");
  await page.getByRole("tree").getByText("e2e-mail.trigger.yaml", { exact: true }).click();
  return page.getByTestId("trigger-form");
};
const yaml = async (page: Page) => {
  await page.getByRole("button", { name: "YAML", exact: true }).click();
  const t = await editorText(page);
  await page.getByRole("button", { name: "Form", exact: true }).click();
  return t;
};

test("shows and changes a mail trigger", async ({ page }) => {
  const form = await open(page);
  await expect(form).toContainText("Mailbox · starts workflow e2e-mail-target");
  await expect(form.getByRole("radio", { name: /^Mailbox/ })).toHaveAttribute("aria-checked", "true");
  await expect(form.locator('[data-field="with.connection"]').getByRole("combobox")).toHaveValue("e2e-box");
  await expect(form.locator('[data-field="params"]')).toContainText("In a mail trigger {{ … }} may use trigger.mail, the new mail");
  await expect(page.getByRole("group", { name: "trigger.mail in params" })).toContainText("The new mail; nil with Run of the trigger");

  // retry field by field; empty is the default.
  const retry = form.locator('[data-field="with.retry"]');
  const attempts = retry.getByRole("textbox", { name: "Retry" });
  await expect(attempts).toHaveAttribute("placeholder", "3 (default)");
  await attempts.fill("5");
  await attempts.press("Enter");
  await expect.poll(() => yaml(page)).toContain("  retry:\n    attempts: 5\n");
  await form.getByRole("button", { name: "Exponential" }).click();
  await expect.poll(() => yaml(page)).toContain("  retry:\n    attempts: 5\n    strategy: exponential\n");

  // A problem of the check stands at its field.
  await attempts.fill("200");
  await attempts.press("Enter");
  await expect(retry.getByRole("alert")).toContainText("attempts must be a number from 1 to 100");
  await attempts.fill("");
  await attempts.press("Enter");
  await expect(retry.getByRole("alert")).toHaveCount(0);

  // Mark as read instead of moving: moveTo goes, and comes back empty as a required field.
  const after = form.locator('[data-field="with.after"]').getByRole("combobox");
  const moveTo = form.locator('[data-field="with.moveTo"]');
  await expect(moveTo).toBeVisible();
  await after.selectOption("read");
  await expect(moveTo).toHaveCount(0);
  expect(await yaml(page)).not.toContain("moveTo");
  await after.selectOption("");
  await expect(moveTo.getByRole("alert")).toContainText('missing required field "moveTo"');
});

test("a folder of the project does not become a folder of the mailbox", async ({ page }) => {
  const form = await open(page);
  await form.getByRole("radio", { name: /New files in a folder/ }).click();
  await expect(form.getByRole("status")).toContainText("connection, moveTo were removed");
  const folder = form.locator('[data-field="with.folder"]').getByRole("textbox");
  await fillCode(folder, "inbox");
  await folder.press("Enter");
  await expect.poll(() => yaml(page)).toContain("  folder: inbox\n");
  await form.getByRole("radio", { name: /^Mailbox/ }).click();
  await expect(form.getByRole("status")).toContainText("folder was removed");
  await expect(form.locator('[data-field="with.connection"]').getByRole("alert")).toContainText('missing required field "connection"');
});

test("creates a mail trigger for a mailbox", async ({ page, request }) => {
  await page.goto("/");
  await page.getByRole("button", { name: "New", exact: true }).click();
  await page.getByRole("menu", { name: "New" }).getByRole("menuitem", { name: /^Trigger/ }).click();
  const dialog = page.getByRole("dialog", { name: "New trigger" });
  await dialog.getByRole("textbox", { name: "Name" }).fill("e2e-mail-new");
  await dialog.getByRole("radio", { name: /^Mailbox/ }).click();
  await expect(dialog.getByRole("combobox", { name: "Connection" })).toHaveValue("e2e-box");
  await expect(dialog).toContainText("Moves mails to INBOX/Done after a successful run");
  await dialog.getByRole("combobox", { name: "Starts" }).selectOption("workflow:e2e-mail-target");
  await dialog.getByRole("button", { name: "Create" }).click();
  await expect(page.getByTestId("trigger-form")).toContainText("Mailbox · starts workflow e2e-mail-target");
  const t = await (await request.get(`/api/v1/files/${created}`)).text();
  expect(t).toBe("kind: Trigger\napiVersion: runnel/v1\ntype: mail\nworkflow: e2e-mail-target\nenabled: false\nwith:\n  connection: e2e-box\n  moveTo: INBOX/Done\n");
});
