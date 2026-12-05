import type { Page } from "@playwright/test";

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
