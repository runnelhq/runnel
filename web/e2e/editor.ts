import { expect, type Locator, type Page } from "@playwright/test";

/**
 * The whole text of the YAML editor (E9). The editor draws only the lines in view, so the
 * text comes from its state: CodeMirror keeps its view at the content element (the same
 * way EditorView.findFromDOM finds it; @codemirror/view is pinned in package.json).
 */
/**
 * The text of the clipboard, for expect.poll. Firefox now and then refuses to read it
 * ("Clipboard read operation is not allowed"), and a rejected call ends expect.poll at
 * once; "" lets the poll try again until the expected text is there or the time is up.
 */
export function clipboardText(page: Page): Promise<string> {
  return page.evaluate(() => navigator.clipboard.readText()).catch(() => "");
}

export async function editorText(page: Page): Promise<string> {
  return page
    .getByTestId("yaml-editor")
    .locator(".cm-content")
    .evaluate((el) => (el as unknown as { cmTile: { root: { view: { state: { doc: { toString(): string } } } } } }).cmTile.root.view.state.doc.toString());
}

/**
 * Replaces the text of a CodeMirror field (#795). Locator.fill selects the text through
 * the DOM and inserts at once; CodeMirror takes over that selection only a moment later, so
 * now and then the text lands before the old one ("30 6 * * *0 2 * * 1-5") or "" deletes
 * nothing. Ctrl+A goes through the editor's own keymap and sets its selection at once.
 */
export async function fillCode(box: Locator, text: string): Promise<void> {
  await box.click();
  await box.press("ControlOrMeta+a");
  if (text === "") await box.press("Delete");
  else await box.page().keyboard.insertText(text);
}

const quoted = (value: string) => `[role="option"][data-value=${JSON.stringify(value)}]`;

/** Chooses an entry of a Select by its value, like selectOption for the list of the browser. */
export async function choose(select: Locator, value: string): Promise<void> {
  await select.click();
  await select.page().locator(quoted(value)).click();
}

/** The texts of the entries of a Select: with their additional text; the list closes again. */
export async function optionsOf(select: Locator): Promise<string[]> {
  await select.click();
  const texts = await select.page().getByRole("listbox").getByRole("option").allInnerTexts();
  await select.page().keyboard.press("Escape");
  return texts.map((t) => t.replace(/\s+/g, " ").trim());
}

/** Checks the value a Select shows. */
export const expectChosen = (select: Locator, value: string) => expect(select).toHaveAttribute("data-value", value);

/** The menu "More" at the end of the header (mockup E58), opened. */
export async function openMore(page: Page): Promise<Locator> {
  await page.getByRole("banner").getByRole("button", { name: "More", exact: true }).click();
  return page.getByRole("menu", { name: "More" });
}

/** Chooses the theme in the menu "More". */
export async function chooseTheme(page: Page, theme: "System" | "Light" | "Dark"): Promise<void> {
  await (await openMore(page)).getByRole("menuitemradio", { name: theme }).click();
}
