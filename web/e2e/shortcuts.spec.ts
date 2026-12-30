import { expect, test } from "@playwright/test";

// The overview of the keyboard shortcuts (mockup E29): opens with "?" (not while typing), Ctrl+/
// and the keyboard in the header; the search filters by action and keys; Esc closes it.
// Against "runnel serve ../examples/hello"; nothing is saved.

test("the overview of the shortcuts opens, filters and closes", async ({ page }) => {
  await page.goto("/");
  const header = page.getByRole("button", { name: "Keyboard shortcuts" });
  await expect(header).toHaveAttribute("data-tip", "Keyboard shortcuts");
  await expect(header).toHaveAttribute("data-tip-keys", "?");

  // "?" opens it; the search field has the focus and the count names all shortcuts.
  await page.locator("body").press("?");
  const dialog = page.getByRole("dialog", { name: "Keyboard shortcuts" });
  await expect(dialog).toBeVisible();
  await expect(header).toHaveAttribute("aria-pressed", "true");
  const search = dialog.getByRole("textbox", { name: "Search actions or keys" });
  await expect(search).toBeFocused();
  const total = Number((await dialog.getByText(/^\d+ shortcuts$/).textContent())?.split(" ")[0]);
  expect(total).toBeGreaterThan(20);
  for (const g of ["General", "Files and tabs", "Layout", "Canvas", "Palette and reference", "Expressions", "Lists", "Dialogs and menus"]) {
    await expect(dialog.getByRole("heading", { name: g, exact: true })).toBeVisible();
  }
  await expect(dialog).toContainText("Shown for Windows and Linux");

  // Typing "?" in the search does not open a second dialog; the search filters and marks.
  await search.fill("run");
  await expect(dialog.getByText(new RegExp(`^\\d+ of ${total}$`))).toBeVisible();
  await expect(dialog.locator("mark").first()).toHaveText(/run/i);
  await expect(dialog).toContainText("Run with other values…");
  await expect(dialog).not.toContainText("Undo");
  // By keys too.
  await search.fill("ctrl+shift+l");
  await expect(dialog).toContainText("List of open files");
  await search.fill("nothing like this");
  await expect(dialog).toContainText("No shortcut matches");

  // Esc closes; Ctrl+/ opens again, also from a text field; the × closes.
  await page.keyboard.press("Escape");
  await expect(dialog).toHaveCount(0);
  await expect(header).toHaveAttribute("aria-pressed", "false");
  await page.getByRole("textbox", { name: /^Search (actions|transforms)$/ }).click();
  await page.keyboard.press("?");
  await expect(dialog).toHaveCount(0); // typing a question mark
  await page.keyboard.press("Control+/");
  await expect(dialog).toBeVisible();
  await dialog.getByRole("button", { name: "Close" }).click();
  await expect(dialog).toHaveCount(0);

  // The keyboard in the header opens it.
  await header.click();
  await expect(dialog).toBeVisible();
  await page.mouse.click(5, 400); // the backdrop
  await expect(dialog).toHaveCount(0);
});

test("on macOS the overview shows the symbols of the Mac", async ({ browser }) => {
  const context = await browser.newContext({ userAgent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36" });
  const page = await context.newPage();
  await page.addInitScript(() => Object.defineProperty(navigator, "platform", { get: () => "MacIntel" }));
  await page.goto("/");
  await expect(page.getByRole("button", { name: "Keyboard shortcuts" })).toHaveAttribute("data-tip", "Keyboard shortcuts");
  await expect(page.getByRole("button", { name: "Keyboard shortcuts" })).toHaveAttribute("data-tip-keys", "?");
  // The editor has loaded (and listens to keys) once the files are there.
  await expect(page.getByRole("tree", { name: "Project files" })).toContainText("hello.workflow.yaml");
  await page.keyboard.press("Meta+/");
  const dialog = page.getByRole("dialog", { name: "Keyboard shortcuts" });
  await expect(dialog).toContainText("Shown for macOS");
  // Redo only with ⌘⇧Z (decision for mockup E29).
  const redo = dialog.getByText("Redo", { exact: true }).locator("xpath=..");
  await expect(redo.locator("kbd")).toHaveText(["⌘", "⇧", "Z"]);
  await context.close();
});
