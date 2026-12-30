import { editorText, fillCode } from "./editor";
import type { Page } from "@playwright/test";
import { expect, test } from "./copy";

// Expression editor (roadmap S35a, mockup design/mockups/s35-expressions.html): fields of
// the properties panel and link conditions with highlighting, suggestions, signature help
// and problems at their position. Runs against the server on a temporary copy of
// examples/hello (e2e/copy.ts, one per worker), like edit.spec.ts.
test.describe.configure({ mode: "serial" });

const path = "workflows/expressions.workflow.yaml";
const fileURL = `/api/v1/files/${path}`;
const original = `kind: Workflow
apiVersion: runnel/v1
description: orders
parameters:
  - name: ORDERS
    type: int
    default: "7"
  - name: DAY
    default: "2026-11-19"
actions:
  - id: start
    type: core.start
  - id: check
    type: core.log
    with:
      message: "Checking \${TARGET}"
  - id: many
    type: core.log
    with:
      message: Many
links:
  - { from: start, to: check }
  - { from: check, to: many }
layout:
  start: { x: 40, y: 120 }
  check: { x: 280, y: 120 }
  many: { x: 520, y: 120 }
`;

test.beforeEach(async ({ request }) => {
  await request.put(fileURL, { headers: { "If-Match": "*" }, data: original });
});

async function open(page: Page) {
  await page.goto("/");
  await page.getByRole("tree").getByText("expressions.workflow.yaml", { exact: true }).click();
  await expect(page.getByTestId("node-check")).toBeVisible();
}

async function yaml(page: Page) {
  await page.getByRole("button", { name: "YAML", exact: true }).click();
  const text = await editorText(page);
  await page.getByRole("button", { name: "Canvas", exact: true }).click();
  return text;
}

const panel = (page: Page) => page.getByRole("region", { name: "Properties" });
const message = (page: Page) => panel(page).locator('[data-field="with.message"]').getByRole("textbox");
const suggestions = (page: Page) => page.getByRole("listbox");

async function selectCheck(page: Page) {
  await page.getByTestId("node-check").click();
  await expect(message(page)).toHaveText("Checking ${TARGET}");
}

test("suggests names after {{ and inserts them", async ({ page }) => {
  await open(page);
  await selectCheck(page);
  await message(page).click();
  await page.keyboard.press("End");

  // "{{" adds the closing braces and opens the suggestions: context and functions.
  await page.keyboard.type(" {{");
  await expect(message(page)).toHaveText("Checking ${TARGET} {{  }}");
  await expect(suggestions(page).getByRole("option", { name: /params/ })).toBeVisible();
  await expect(suggestions(page).getByRole("option", { name: /formatDate/ })).toBeVisible();
  // The action itself (S78); transform only in pipelines.
  await expect(suggestions(page).getByRole("option", { name: /^C action map/ })).toBeVisible();
  await expect(suggestions(page).getByRole("option", { name: /^C transform map/ })).toHaveCount(0);

  // After "params." the parameters of the workflow, with their type.
  await page.keyboard.type("params.");
  await expect(suggestions(page).getByRole("option")).toHaveCount(2);
  await expect(suggestions(page).getByRole("option").first()).toContainText("ORDERS");
  await expect(suggestions(page).getByRole("option").first()).toContainText("int");
  await page.waitForTimeout(100); // see interactionDelay below
  await page.keyboard.press("Enter");
  await expect(message(page)).toHaveText("Checking ${TARGET} {{ params.ORDERS }}");
  // A check of the text while it was typed (e.g. "{{ par }}": unknown name) may still mark a part of
  // it and split the highlighting; the check after the pause removes the mark.
  await expect(message(page).locator(".rx-error, .rx-bracket")).toHaveCount(0);
  await expect(message(page).locator(".rx-root")).toHaveText("params");

  // Leaving the field applies it (Enter adds a line: the message may span several lines).
  await message(page).blur();
  await expect.poll(() => yaml(page)).toContain("      message: Checking ${TARGET} {{ params.ORDERS }}\n");
});

test("shows the signature of a function and common date patterns", async ({ page }) => {
  await open(page);
  await selectCheck(page);
  await message(page).click();
  await page.keyboard.press("End");
  await page.keyboard.type(" {{");
  await page.keyboard.type("formatDate(today(), '");
  await expect(page.locator(".rx-signature")).toContainText("formatDate(date, pattern) → string");
  await expect(page.locator(".rx-signature-current")).toHaveText("pattern");
  await expect(suggestions(page).getByRole("option").first()).toContainText("'dd.MM.yyyy'");
  // CodeMirror accepts a suggestion only 75 ms after the list opened (interactionDelay).
  await page.waitForTimeout(100);
  await page.keyboard.press("Enter");
  await expect(message(page)).toHaveText("Checking ${TARGET} {{ formatDate(today(), 'dd.MM.yyyy' }}");

  // Pointing at a variable shows its value from the project.
  await message(page).locator(".rx-var").hover();
  await expect(page.locator(".rx-hover")).toContainText("${TARGET} = World");
  await expect(page.locator(".rx-hover")).toContainText("project.yaml");
  // In the colours of the theme, not in the light container of CodeMirror.
  expect(await page.locator(".rx-hover").evaluate((el) => getComputedStyle(el.closest(".cm-tooltip-hover")!).backgroundColor)).toBe("rgba(0, 0, 0, 0)");
});

test("suggests the functions for parts of a text and shows their signature", async ({ page }) => {
  await open(page);
  await selectCheck(page);
  await message(page).click();
  await page.keyboard.press("End");
  await page.keyboard.type(" {{matchR");
  await expect(suggestions(page).getByRole("option", { name: /matchRegex/ })).toContainText("map");
  await page.keyboard.type("egex(params.ORDERS, ");
  await expect(page.locator(".rx-signature")).toContainText("matchRegex(text, pattern) → map");
  await expect(page.locator(".rx-signature-current")).toHaveText("pattern");
});

test("marks an unknown name and offers the correction", async ({ page }) => {
  await open(page);
  await selectCheck(page);
  await fillCode(message(page), "Last: {{ reslt.output }}");
  await message(page).blur();
  const field = panel(page).locator('[data-field="with.message"]');
  await expect(field.getByRole("alert")).toContainText("unknown name reslt – did you mean result?");
  await expect(field.locator(".rx-error")).toHaveText("reslt");
  await field.getByRole("button", { name: "Replace with result" }).click();
  await expect(field.getByRole("alert")).toHaveCount(0);
  await expect.poll(() => yaml(page)).toContain('      message: "Last: {{ result.output }}"\n');
});

test("writes a link condition as an expression", async ({ page }) => {
  await open(page);
  await page.getByTestId("link-1").click();
  await page.keyboard.press("Escape"); // closes the link menu, the link stays selected
  const link = panel(page).getByTestId("link-properties");
  await link.getByRole("group", { name: "Condition" }).getByRole("button", { name: "ƒ Expr." }).click();
  const editor = link.getByTestId("link-expression").getByRole("textbox");
  await expect(editor).toHaveText("{{  }}");
  // Nothing written yet: the file is unchanged.
  await expect(page.getByTestId("unsaved")).toHaveCount(0);

  // Without braces, the text is taken as expression.
  await fillCode(editor, "params.ORDERS > 3 && results.check.success");
  await editor.blur();
  await expect(page.getByTestId("link-1")).toHaveAttribute("data-kind", "expression");
  await expect.poll(() => yaml(page)).toContain('  - { from: check, to: many, when: "{{ params.ORDERS > 3 && results.check.success }}" }\n');

  // The fields of a result are suggested after "results.<id>.".
  await page.getByTestId("link-1").click();
  await page.keyboard.press("Escape");
  await expect(editor).toHaveText("{{ params.ORDERS > 3 && results.check.success }}");
  // Ctrl+Space asks for suggestions anywhere.
  await fillCode(editor, "{{ results.check.");
  await page.keyboard.press("Control+Space");
  await expect(suggestions(page).getByRole("option", { name: /durationMs/ })).toBeVisible();

  // Back to a simple condition.
  await page.keyboard.press("Escape");
  await link.getByRole("group", { name: "Condition" }).getByRole("button", { name: "✔ Success" }).click();
  await expect.poll(() => yaml(page)).toContain("  - { from: check, to: many }\n");
});

test("edits a field in the larger editor with the reference", async ({ page }) => {
  await open(page);
  await selectCheck(page);
  const field = panel(page).locator('[data-field="with.message"]');
  await field.getByRole("button", { name: "Open the larger editor" }).click();
  const dialog = page.getByRole("dialog", { name: "Edit Message" });
  await expect(dialog).toContainText("check · with.message");
  const editor = dialog.getByTestId("expression-dialog-editor").getByRole("textbox");
  await expect(editor).toHaveText("Checking ${TARGET}");
  await expect(editor).toBeFocused();
  await expect(dialog.locator(".cm-lineNumbers")).toContainText("1");
  await expect(dialog.getByTestId("expression-dialog-status")).toHaveText("✔ No problems · result is text");

  // The reference lists the parameters and the functions; the search narrows it down.
  const ref = dialog.getByRole("list", { name: "Reference" });
  await expect(ref).toContainText("params.ORDERS");
  await expect(ref).toContainText("formatDate(date, pattern)");
  await dialog.getByRole("textbox", { name: "Search names and functions" }).fill("pad");
  await expect(ref.getByRole("listitem")).toHaveCount(2);

  // A click inserts at the cursor; outside of an expression with {{ … }} around it.
  await editor.click();
  await page.keyboard.press("Control+End");
  await page.keyboard.type(" ");
  await ref.getByRole("listitem", { name: /padLeft/ }).click();
  await expect(editor).toHaveText("Checking ${TARGET} {{ padLeft( }}");
  await page.keyboard.type("params.ORDERS, 3, '0')");
  await expect(dialog.getByTestId("expression-dialog-status")).toHaveText("Checked when applied · result is text");

  // Ctrl+S is kept from the page behind the dialog; the dialog and its text stay.
  await page.keyboard.press("Control+s");
  await expect(dialog).toBeVisible();
  await expect(editor).toHaveText("Checking ${TARGET} {{ padLeft(params.ORDERS, 3, '0') }}");

  // Ctrl+Enter applies, the field and the file follow.
  await page.keyboard.press("Control+Enter");
  await expect(dialog).toHaveCount(0);
  await expect(field.getByRole("textbox")).toHaveText("Checking ${TARGET} {{ padLeft(params.ORDERS, 3, '0') }}");
  await expect.poll(() => yaml(page)).toContain("      message: Checking ${TARGET} {{ padLeft(params.ORDERS, 3, '0') }}\n");

  // Ctrl+Shift+E opens it from the field; Escape leaves the field unchanged.
  await selectCheck2(page);
  await field.getByRole("textbox").click();
  await page.keyboard.press("Control+Shift+E");
  await expect(dialog).toBeVisible();
  await page.keyboard.press("Control+End");
  await page.keyboard.type(" changed {{");
  // The first Escape closes the suggestions, the second the dialog.
  await expect(suggestions(page)).toBeVisible();
  await page.waitForTimeout(100); // CodeMirror's interactionDelay, see above
  await page.keyboard.press("Escape");
  await expect(suggestions(page)).toHaveCount(0);
  await expect(dialog).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(dialog).toHaveCount(0);
  await expect(field.getByRole("textbox")).toHaveText("Checking ${TARGET} {{ padLeft(params.ORDERS, 3, '0') }}");
});

async function selectCheck2(page: Page) {
  await page.getByTestId("node-check").click();
  await expect(message(page)).toContainText("padLeft");
}

// A variable added to project.yaml while a workflow is open is offered at once: the
// suggestions of ${…} and of the expression dialog are loaded again after the save.
test("offers a variable added to project.yaml without reloading the page", async ({ page, request }) => {
  const projectURL = "/api/v1/files/project.yaml";
  const project = await (await request.get(projectURL)).text();
  try {
    await open(page);
    await selectCheck(page);

    await page.getByRole("tree").getByText("project.yaml", { exact: true }).click();
    await page.getByRole("button", { name: "YAML", exact: true }).click();
    const editor = page.getByTestId("yaml-editor").locator(".cm-content");
    await editor.click();
    await page.keyboard.press("ControlOrMeta+End");
    await page.keyboard.type("  ADDED_LATER: hello");
    await page.keyboard.press("Control+s");
    await expect.poll(async () => (await request.get(projectURL)).text()).toContain("ADDED_LATER: hello");

    await page.getByRole("tree").getByText("expressions.workflow.yaml", { exact: true }).click();
    await selectCheck(page);
    await message(page).click();
    await page.keyboard.press("End");
    await page.keyboard.type(" ${ADDED");
    await expect(suggestions(page).getByRole("option", { name: /ADDED_LATER/ })).toBeVisible();
  } finally {
    await request.put(projectURL, { headers: { "If-Match": "*" }, data: project });
  }
});

// In pipelines (S77): after "record." the fields of the records arriving at the transform,
// with their type (from /validate, as for runnel-field); a name that is no identifier is
// inserted as record["…"]; a field of core.calculate can use the fields calculated before it.
const pipelinePath = "pipelines/record-fields.pipeline.yaml";
const pipeline = `kind: Pipeline
apiVersion: runnel/v1
description: record-fields
transforms:
  - id: rows
    type: core.generate-rows
    with:
      count: 2
      fields:
        - { name: amount, value: 9.95 }
        - { name: unit price, value: 2 }
  - id: calc
    type: core.calculate
    with:
      fields:
        - name: gross
          value: "{{ record.amount * 2 }}"
        - name: label
          value: total
  - id: keep
    type: core.filter
    with:
      condition: "{{ record.amount > 0 }}"
links:
  - { from: rows, to: calc }
  - { from: calc, to: keep }
layout:
  rows: { x: 40, y: 120 }
  calc: { x: 280, y: 120 }
  keep: { x: 520, y: 120 }
`;

test("suggests the fields of the incoming records in a pipeline", async ({ page, request }) => {
  await request.put(`/api/v1/files/${pipelinePath}`, { headers: { "If-Match": "*" }, data: pipeline });
  await page.goto("/");
  await page.getByRole("tree").getByText("record-fields.pipeline.yaml", { exact: true }).click();
  await page.getByTestId("node-keep").click();
  const condition = panel(page).locator('[data-field="with.condition"]').getByRole("textbox");
  await expect(condition).toHaveText("{{ record.amount > 0 }}");

  // The fields of the records from calc: those of rows and the calculated ones, with their type.
  await fillCode(condition, "{{ record.");
  await page.keyboard.press("Control+Space");
  const options = suggestions(page).getByRole("option");
  await expect(options.filter({ hasText: "amount" })).toContainText("float");
  await expect(options.filter({ hasText: "gross" })).toBeVisible();
  await expect(options.filter({ hasText: "label" })).toBeVisible();
  // A name that is no identifier is written with brackets.
  await options.filter({ hasText: "unit price" }).click();
  await expect(condition).toHaveText('{{ record["unit price"]');
  await page.keyboard.type(" > 1 }}");
  await condition.blur();
  await expect.poll(() => yaml(page)).toContain('condition: "{{ record[\\"unit price\\"] > 1 }}"');

  // The larger editor lists the fields in its reference and suggests them too.
  await page.getByTestId("node-keep").click();
  await panel(page).locator('[data-field="with.condition"]').getByRole("button", { name: "Open the larger editor" }).click();
  const dialog = page.getByRole("dialog", { name: "Edit Condition" });
  const ref = dialog.getByRole("list", { name: "Reference" });
  await expect(ref).toContainText("record.amount");
  await expect(ref).toContainText('record["unit price"]');
  const editor = dialog.getByTestId("expression-dialog-editor").getByRole("textbox");
  await editor.click();
  await page.keyboard.press("Control+End");
  await page.keyboard.type(" && {{ record.gr");
  await expect(suggestions(page).getByRole("option", { name: /gross/ })).toBeVisible();
  await page.waitForTimeout(100); // CodeMirror's interactionDelay, see above
  await page.keyboard.press("Enter");
  await expect(editor).toContainText("{{ record.gross }}");
  await page.keyboard.press("Escape");
  await expect(dialog).toHaveCount(0);

  // In core.calculate, the second field may use the first, the first not the second.
  await page.getByTestId("node-calc").click();
  const list = panel(page).getByTestId("list-fields");
  const second = list.getByRole("listitem", { name: "field 2" });
  await second.getByRole("button", { expanded: false }).click();
  await fillCode(second.getByRole("textbox").last(), "{{ record.");
  await page.keyboard.press("Control+Space");
  await expect(options.filter({ hasText: "gross" })).toContainText("calculated");
  await expect(options.filter({ hasText: "amount" })).toBeVisible();
  await expect(options.filter({ hasText: "label" })).toHaveCount(0);
  await page.keyboard.press("Escape");
});

// record in pipelines (E33): pointing at record.<name> shows its type and the transform it
// comes from; record is highlighted as a name only where records arrive; the path of an output
// is evaluated once per run (S79) and does not offer record.
const oncePath = "pipelines/record-once.pipeline.yaml";
const oncePipeline = `kind: Pipeline
apiVersion: runnel/v1
description: record-once
transforms:
  - id: rows
    type: core.generate-rows
    with:
      count: 2
      fields:
        - { name: amount, value: 9.95 }
  - id: keep
    type: core.filter
    with:
      condition: "{{ record.amount > 0 }}"
  - id: out
    type: csv.output
    with:
      path: "out/{{ transform.id }}.csv"
links:
  - { from: rows, to: keep }
  - { from: keep, to: out }
layout:
  rows: { x: 40, y: 120 }
  keep: { x: 280, y: 120 }
  out: { x: 520, y: 120 }
`;

test("describes the fields of record and leaves it out where there is none", async ({ page, request }) => {
  await request.put(`/api/v1/files/${oncePath}`, { headers: { "If-Match": "*" }, data: oncePipeline });
  await page.goto("/");
  await page.getByRole("tree").getByText("record-once.pipeline.yaml", { exact: true }).click();
  await page.getByTestId("node-keep").click();
  const condition = panel(page).locator('[data-field="with.condition"]').getByRole("textbox");
  await expect(condition).toHaveText("{{ record.amount > 0 }}");
  await expect(condition.locator(".rx-root", { hasText: "record" })).toHaveCount(1);
  await pointAt(page, condition, "amount");
  const tip = page.locator(".rx-hover");
  await expect(tip).toContainText("record.amount: float");
  await expect(tip).toContainText("Field of the incoming record · from rows");
  // Where records arrive, record is offered.
  const options = suggestions(page).getByRole("option");
  const record = options.filter({ has: page.locator(".cm-completionLabel", { hasText: /^record$/ }) });
  await fillCode(condition, "{{ ");
  await page.keyboard.press("Control+Space");
  await expect(record).toHaveCount(1);
  await page.keyboard.press("Escape");

  // The path of the output: transform, but no record, also not highlighted.
  await page.getByTestId("node-out").click();
  const path = panel(page).locator('[data-field="with.path"]').getByRole("textbox");
  await expect(path).toHaveText("out/{{ transform.id }}.csv");
  await fillCode(path, "{{ record.x }} {{ ");
  await expect(path.locator(".rx-root", { hasText: "record" })).toHaveCount(0);
  await page.keyboard.press("Control+Space");
  await expect(options.filter({ has: page.locator(".cm-completionLabel", { hasText: /^transform$/ }) })).toHaveCount(1);
  await expect(record).toHaveCount(0);
  await page.keyboard.press("Escape");
});

// core.set (S133b): in a value, values. offers the values above it; elsewhere,
// results.<id>.output. offers the values of a core.set; pointing at one shows its type.
const setPath = "workflows/set-values.workflow.yaml";
const setWorkflow = `kind: Workflow
apiVersion: runnel/v1
description: set-values
actions:
  - id: start
    type: core.start
  - id: period
    type: core.set
    with:
      values:
        - name: from
          type: date
          description: First day of the month
          value: "{{ today() }}"
        - name: until
          type: date
          value: "{{ addDays(values.from, 30) }}"
  - id: report
    type: core.log
    with:
      message: "From {{ results.period.output.from }}"
links:
  - { from: start, to: period }
  - { from: period, to: report }
layout:
  start: { x: 40, y: 120 }
  period: { x: 280, y: 120 }
  report: { x: 520, y: 120 }
`;

/** Points at the text in a field of expressions: the middle of its first occurrence. */
async function pointAt(page: Page, field: ReturnType<Page["locator"]>, text: string) {
  const box = await field.evaluate((el, t) => {
    const walker = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
    let all = "";
    const nodes: [Text, number][] = [];
    for (let n = walker.nextNode(); n; n = walker.nextNode()) {
      nodes.push([n as Text, all.length]);
      all += n.textContent ?? "";
    }
    const at = all.indexOf(t) + Math.floor(t.length / 2);
    const [node, start] = nodes.filter(([, s]) => s <= at).pop()!;
    const range = document.createRange();
    range.setStart(node, at - start);
    range.setEnd(node, at - start + 1);
    const r = range.getBoundingClientRect();
    return { x: r.x + r.width / 2, y: r.y + r.height / 2 };
  }, text);
  await page.mouse.move(box.x, box.y);
}

test("suggests and describes the values of core.set", async ({ page, request }) => {
  await request.put(`/api/v1/files/${setPath}`, { headers: { "If-Match": "*" }, data: setWorkflow });
  await page.goto("/");
  await page.getByRole("tree").getByText("set-values.workflow.yaml", { exact: true }).click();

  // The message of report: the values of period with their type.
  await page.getByTestId("node-report").click();
  const msg = message(page);
  await expect(msg).toHaveText("From {{ results.period.output.from }}");
  await pointAt(page, msg, "output.from");
  const tip = page.locator(".rx-hover");
  await expect(tip).toContainText("results.period.output.from: date");
  await expect(tip).toContainText("First day of the month");
  await fillCode(msg, "{{ results.period.output.");
  await page.keyboard.press("Control+Space");
  const options = suggestions(page).getByRole("option");
  await expect(options.filter({ hasText: "from" })).toContainText("date");
  await expect(options.filter({ hasText: "until" })).toBeVisible();
  await page.keyboard.press("Escape");

  // The form of period: the values as a list; the second may use the first, not itself.
  await page.getByTestId("node-period").click();
  const list = panel(page).getByTestId("list-values");
  const second = list.getByRole("listitem", { name: "value 2" });
  await second.getByRole("button", { expanded: false }).click();
  const value = second.getByRole("textbox").last();
  await expect(value).toHaveText("{{ addDays(values.from, 30) }}");
  await pointAt(page, value, "values.from");
  await expect(tip).toContainText("values.from: date");
  await fillCode(value, "{{ values.");
  await page.keyboard.press("Control+Space");
  await expect(options.filter({ hasText: "from" })).toContainText("date");
  await expect(options.filter({ hasText: "until" })).toHaveCount(0);
  await page.keyboard.press("Escape");
});

// Enter right after typing in a field of one line, while it still looks for suggestions: it
// applies the value and adds nothing to it (it was a line break, turned into a space).
test("applies the value with Enter right after typing", async ({ page, request }) => {
  await request.put(fileURL, { headers: { "If-Match": "*" }, data: original.replace("type: core.log\n    with:\n      message: Many", "type: file.exists\n    with:\n      path: old") });
  await open(page);
  await page.getByTestId("node-many").click();
  const field = panel(page).locator('[data-field="with.path"]').getByRole("textbox");
  for (const text of ["inbox", "daily", "a"]) {
    await fillCode(field, text);
    await page.keyboard.press("Enter");
    await expect.poll(() => yaml(page)).toContain(`      path: ${text}\n`);
  }
});
