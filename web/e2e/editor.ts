import type { Locator, Page } from "@playwright/test";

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
