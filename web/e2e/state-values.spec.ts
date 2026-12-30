import { expect, test } from "./copy";
import { editorText, fillCode } from "./editor";

// Several values with one Get State or Set State (S166): the list in the form and the names
// of the values in expressions of later actions.
const path = "workflows/several.workflow.yaml";
const text = `kind: Workflow
apiVersion: runnel/v1
actions:
  - id: start
    type: core.start
  - id: state
    type: core.get-state
    with:
      values:
        - { name: since, key: orders.changed, type: datetime }
  - id: say
    type: core.log
    with:
      message: since
  - id: keep
    type: core.set-state
    with:
      values:
        - { key: orders.changed, value: "{{ now() }}" }
links:
  - { from: start, to: state }
  - { from: state, to: say }
  - { from: say, to: keep }
layout:
  start: { x: 40, y: 120 }
  state: { x: 280, y: 120 }
  say: { x: 520, y: 120 }
  keep: { x: 760, y: 120 }
`;

test.beforeEach(({ request }) => request.put(`/api/v1/files/${path}`, { headers: { "If-Match": "*" }, data: text }));
test.afterEach(({ request }) => request.delete(`/api/v1/files/${path}`, { headers: { "If-Match": "*" } }));

test("adds a value to the list and suggests its name", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("tree").getByText("several.workflow.yaml", { exact: true }).click();
  await page.getByTestId("node-state").click();
  const list = page.getByRole("region", { name: "Properties" }).getByTestId("list-values");
  await list.getByRole("button", { name: "Add value" }).click();
  const added = list.getByRole("listitem").last();
  await fillCode(added.getByRole("textbox").nth(0), "last");
  await page.keyboard.press("Tab");
  await fillCode(added.getByRole("textbox").nth(1), "orders.last-id");
  await page.keyboard.press("Tab");
  await page.getByRole("button", { name: "YAML", exact: true }).click();
  await expect.poll(() => editorText(page)).toContain("{ name: last, key: orders.last-id }");
  await page.getByRole("button", { name: "Canvas", exact: true }).click();

  await page.getByTestId("node-say").click();
  const message = page.getByRole("region", { name: "Properties" }).locator('[data-field="with.message"]').getByRole("textbox");
  const options = page.getByRole("listbox").getByRole("option");
  await fillCode(message, "{{ results.state.output.values.");
  await page.keyboard.press("Control+Space");
  await expect(options.filter({ hasText: "since" })).toContainText("datetime");
  await expect(options.filter({ hasText: "last" })).toContainText("string");
});
