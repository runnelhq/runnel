import type { Page } from "@playwright/test";
import { expect, test } from "./copy";
import { choose, editorText, expectChosen, optionsOf } from "./editor";

// A connection per environment (E57b, mockup design/mockups/e57b-connection-variable.html):
// the list offers variables, the lines below show what they are in each environment.
test.describe.configure({ mode: "serial" });

const head = (kind: string) => `kind: ${kind}\napiVersion: runnel/v1\n`;
const workflow = (connection: string) => `${head("Workflow")}description: e2e-partner
parameters:
  - name: TARGET
    default: partner-ftp
actions:
  - id: start
    type: core.start
  - id: list
    type: transfer.list
    with:
      connection: ${connection}
      folder: /in
links:
  - { from: start, to: list }
`;
const environment = (name: string, text: string) => [`environments/${name}.environment.yaml`, `${head("Environment")}description: ${name}\nvariables:\n${text}`] as const;
const files: Record<string, string> = {
  "connections/partner-ftp.connection.yaml": `${head("Connection")}type: ftps\nwith:\n  host: ftp.example.com\n  user: u\n  password: \${secret:env/E2E_PARTNER}\n`,
  "connections/partner-smb.connection.yaml": `${head("Connection")}type: smb\nwith:\n  host: files.example.com\n  share: in\n  user: u\n  password: \${secret:env/E2E_PARTNER}\n`,
  "workflows/e2e-partner.workflow.yaml": workflow("partner-ftp"),
};
const before = new Map<string, string>();

const put = async (page: Page, path: string, data: string) =>
  expect((await page.request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data })).ok()).toBe(true);

test.beforeEach(async ({ page }) => {
  for (const name of ["dev", "prod"]) {
    const path = `environments/${name}.environment.yaml`;
    if (!before.has(path)) before.set(path, await (await page.request.get(`/api/v1/files/${path}`)).text());
  }
  for (const [path, data] of [...Object.entries(files), environment("dev", "  STAGE: development\n  PARTNER: partner-ftp\n"), environment("prod", "  STAGE: production\n  PARTNER: partner-smb\n")]) await put(page, path, data);
});

test.afterAll(async ({ request }) => {
  for (const [path, data] of before) await request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data });
  for (const path of Object.keys(files)) await request.delete(`/api/v1/files/${path}`, { headers: { "If-Match": "*" } });
});

const field = (page: Page) => page.getByRole("region", { name: "Properties" }).locator('[data-field="with.connection"]');
const lines = (page: Page) => field(page).getByRole("list", { name: "Connection per environment" }).getByRole("button");

async function openStep(page: Page) {
  await page.goto("/");
  await page.getByRole("tree").getByText("e2e-partner.workflow.yaml", { exact: true }).click();
  await page.getByTestId("node-list").click();
}

const yaml = (page: Page) => page.getByRole("button", { name: "YAML", exact: true }).click();

test("a variable is chosen from the list and shows its connection per environment", async ({ page }) => {
  await openStep(page);
  const choice = field(page).getByRole("combobox");
  await expectChosen(choice, "partner-ftp");
  await expect.poll(() => optionsOf(choice)).toContain("${PARTNER} ftps, smb"); // once the variables are loaded
  await expect(lines(page)).toHaveCount(0);
  await choose(choice, "${PARTNER}");
  await expect(lines(page)).toHaveText([/dev\s*partner-ftp\s*ftps/, /prod\s*partner-smb\s*smb/]);
  await expectChosen(choice, "${PARTNER}");
  await expect(choice).toHaveText("${PARTNER}");
  await yaml(page);
  await expect.poll(() => editorText(page)).toContain("connection: ${PARTNER}");
  // A click on a line opens the environment at the variable.
  await page.getByRole("button", { name: "Canvas", exact: true }).click();
  await lines(page).nth(1).click();
  await expect(page.getByRole("tab", { name: /prod\.environment\.yaml/ })).toHaveAttribute("aria-selected", "true");
});

test("a connection is not called missing while the connections load", async ({ page }) => {
  let answer = () => {};
  const asked = new Promise<void>((resolve) => (answer = resolve));
  await page.route("**/api/v1/connections", async (route) => {
    await asked;
    await route.continue();
  });
  await openStep(page);
  const choice = field(page).getByRole("combobox");
  await expect(choice).toHaveText("partner-ftp");
  expect(await optionsOf(choice)).toEqual(["Not set", "partner-ftp", "Variable or expression…"]);
  answer();
  await expect.poll(() => optionsOf(choice)).toContain("${PARTNER} ftps, smb");
});

test("a problem stands at the line of its environment", async ({ page }) => {
  await put(page, "workflows/e2e-partner.workflow.yaml", workflow("${PARTNER}"));
  await put(page, ...environment("prod", "  STAGE: production\n  PARTNER: partner-smbb\n"));
  await openStep(page);
  await expect(lines(page).nth(1)).toHaveText(/prod\s*partner-smbb\s*⚠ Not found/);
  // Not once more below, and no error: the other environment runs.
  await expect(field(page)).not.toContainText("in the project; connections:");
  await expect(field(page).getByRole("alert")).toHaveCount(0);
  await put(page, ...environment("prod", "  STAGE: production\n"));
  await openStep(page);
  await expect(lines(page).nth(1)).toHaveText(/prod\s*–\s*⚠ PARTNER is not defined here/);
});

test("other values are text, with the way back to the list", async ({ page }) => {
  await openStep(page);
  const choice = field(page).getByRole("combobox");
  await choose(choice, ":text");
  const text = field(page).locator(".cm-content");
  await expect(text).toBeFocused();
  // Nothing typed: the connection stays.
  await field(page).getByRole("button", { name: "Choose from list" }).click();
  await expectChosen(choice, "partner-ftp");
  await choose(choice, ":text");
  await expect(text).toBeFocused();
  await page.keyboard.insertText("{{ params.TARGET }}");
  await expect(field(page)).toContainText("⚠ The connection is only known when the run starts; it is checked then");
  await expect(lines(page)).toHaveCount(0);
  await field(page).getByRole("button", { name: "Choose from list" }).click();
  await expectChosen(choice, "{{ params.TARGET }}");
  await choose(choice, "partner-smb");
  await yaml(page);
  await expect.poll(() => editorText(page)).toContain("connection: partner-smb");
});
