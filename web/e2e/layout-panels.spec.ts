import { expect, test, type Page } from "@playwright/test";

// Hiding the panels and maximizing the canvas (mockup design/mockups/e30-panels.html): the
// switches in the header, Ctrl+B, Ctrl+J, Ctrl+Shift+B and Ctrl+Shift+Enter, the double-click on
// a file tab, the note in the status bar, and the hidden panels remembered in the browser.

const sidebar = (page: Page) => page.locator("aside");
const properties = (page: Page) => page.getByRole("region", { name: "Properties" });
const body = (page: Page) => page.getByTestId("bottom-body");
const layout = (page: Page) => page.getByRole("group", { name: "Layout" });
const switchOf = (page: Page, name: string) => layout(page).getByRole("button", { name, exact: true });

async function open(page: Page) {
  await page.goto("/");
  await page.getByRole("tree").getByText("hello.workflow.yaml", { exact: true }).click();
  await expect(page.getByTestId("node-start")).toBeVisible();
  await expect(properties(page)).toBeVisible();
}

test("the switches in the header hide and show the panels", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("tree", { name: "Project files" })).toContainText("hello.workflow.yaml");
  // Without an open file, only the sidebar and maximize can be used.
  await expect(switchOf(page, "Sidebar")).toHaveAttribute("aria-pressed", "true");
  await expect(switchOf(page, "Sidebar")).toHaveAttribute("data-tip", "Hide sidebar");
  await expect(switchOf(page, "Sidebar")).toHaveAttribute("data-tip-keys", "Ctrl+B");
  await expect(switchOf(page, "Sidebar")).toHaveAttribute("aria-keyshortcuts", "Control+B");
  await expect(switchOf(page, "Panel below the canvas")).toBeDisabled();
  await expect(switchOf(page, "Properties panel")).toBeDisabled();
  await expect(switchOf(page, "Properties panel")).toHaveAttribute("data-tip", "The properties panel belongs to the canvas");

  await page.getByRole("tree").getByText("hello.workflow.yaml", { exact: true }).click();
  await expect(properties(page)).toBeVisible();
  await expect(switchOf(page, "Properties panel")).toHaveAttribute("aria-pressed", "true");
  await expect(switchOf(page, "Properties panel")).toHaveAttribute("data-tip", "Hide properties");
  await expect(switchOf(page, "Properties panel")).toHaveAttribute("data-tip-keys", "Ctrl+Shift+B");
  await expect(switchOf(page, "Panel below the canvas")).toHaveAttribute("aria-pressed", "false");

  // Sidebar: hidden without a strip, the canvas takes the room.
  await switchOf(page, "Sidebar").click();
  await expect(sidebar(page)).toBeHidden();
  await expect(switchOf(page, "Sidebar")).toHaveAttribute("aria-pressed", "false");
  await expect(switchOf(page, "Sidebar")).toHaveAttribute("data-tip", "Show sidebar");
  await expect(switchOf(page, "Sidebar")).toHaveAttribute("data-tip-keys", "Ctrl+B");
  await switchOf(page, "Sidebar").click();
  await expect(sidebar(page)).toBeVisible();

  // Panel below: opens Problems at first, then the tab shown last.
  await switchOf(page, "Panel below the canvas").click();
  await expect(body(page)).toBeVisible();
  await expect(page.getByRole("button", { name: /^Problems/ })).toHaveAttribute("aria-expanded", "true");
  await page.getByRole("button", { name: "Log", exact: true }).click();
  await switchOf(page, "Panel below the canvas").click();
  await expect(body(page)).toHaveCount(0);
  await expect(switchOf(page, "Panel below the canvas")).toHaveAttribute("aria-pressed", "false");
  await switchOf(page, "Panel below the canvas").click();
  await expect(page.getByRole("button", { name: "Log", exact: true })).toHaveAttribute("aria-expanded", "true");

  // Properties: the switch and the × in the panel do the same; in the YAML view disabled.
  await switchOf(page, "Properties panel").click();
  await expect(properties(page)).toHaveCount(0);
  await switchOf(page, "Properties panel").click();
  await expect(properties(page)).toBeVisible();
  await page.getByRole("button", { name: "Hide properties" }).click();
  await expect(properties(page)).toHaveCount(0);
  await expect(switchOf(page, "Properties panel")).toHaveAttribute("aria-pressed", "false");
  // Selecting a step does not show them again.
  await page.getByTestId("node-start").click();
  await expect(properties(page)).toHaveCount(0);
  await page.getByRole("button", { name: "YAML", exact: true }).click();
  await expect(switchOf(page, "Properties panel")).toBeDisabled();
});

test("the shortcuts hide the panels, also in a text field, and the browser remembers it", async ({ page }) => {
  await open(page);
  await page.keyboard.press("Control+b");
  await expect(sidebar(page)).toBeHidden();
  await page.keyboard.press("Control+Shift+B");
  await expect(properties(page)).toHaveCount(0);
  await page.keyboard.press("Control+j");
  await expect(body(page)).toBeVisible();
  await page.keyboard.press("Control+j");
  await expect(body(page)).toHaveCount(0);

  // Sidebar and properties stay hidden after a reload.
  await page.reload();
  await expect(page.getByTestId("node-start")).toBeVisible();
  await expect(sidebar(page)).toBeHidden();
  await expect(properties(page)).toHaveCount(0);

  // In a text field of the properties the shortcuts work too.
  await page.keyboard.press("Control+Shift+B");
  await expect(properties(page)).toBeVisible();
  await page.getByTestId("node-greet").click();
  await properties(page).getByRole("textbox").first().click();
  await page.keyboard.press("Control+b");
  await expect(sidebar(page)).toBeVisible();

  // "Reveal in explorer" shows the sidebar.
  await page.keyboard.press("Control+b");
  await expect(sidebar(page)).toBeHidden();
  await page.getByRole("tab", { name: /hello\.workflow\.yaml/ }).click({ button: "right" });
  await page.getByRole("menuitem", { name: /Reveal in explorer/ }).click();
  await expect(sidebar(page)).toBeVisible();

  // The shortcuts are in the overview.
  await page.locator("body").press("?");
  const overview = page.getByRole("dialog", { name: "Keyboard shortcuts" });
  await expect(overview).toContainText("Show / hide sidebar");
  await expect(overview).toContainText("Maximize canvas / restore panels");
  // Not over a dialog.
  await page.keyboard.press("Control+b");
  await expect(sidebar(page)).toBeVisible();
});

test("maximizing shows only the canvas and restores the panels as they were", async ({ page }) => {
  await open(page);
  await page.keyboard.press("Control+j");
  await expect(body(page)).toBeVisible();

  // A double-click on the file tab maximizes.
  const tab = page.getByRole("tab", { name: /hello\.workflow\.yaml/ });
  await expect(tab).toHaveAttribute("data-tip", "workflows/hello.workflow.yaml · double-click: maximize");
  await tab.dblclick();
  await expect(sidebar(page)).toBeHidden();
  await expect(properties(page)).toHaveCount(0);
  await expect(body(page)).toHaveCount(0);
  // The tabs of the panel below stay.
  await expect(page.getByRole("button", { name: /^Problems/ })).toBeVisible();
  await expect(switchOf(page, "Maximize canvas")).toHaveAttribute("aria-pressed", "true");
  await expect(switchOf(page, "Maximize canvas")).toHaveAttribute("data-tip", "Restore panels");
  await expect(switchOf(page, "Maximize canvas")).toHaveAttribute("data-tip-keys", "Ctrl+Shift+Enter");
  const note = page.getByTestId("maximized-note");
  await expect(note).toHaveText("Maximized · Ctrl+Shift+Enter to restore");
  await expect(note).toHaveAttribute("data-tip", "Show the panels again as they were");

  // A click on the note restores all panels.
  await note.click();
  await expect(note).toHaveCount(0);
  await expect(sidebar(page)).toBeVisible();
  await expect(properties(page)).toBeVisible();
  await expect(body(page)).toBeVisible();

  // Ctrl+Shift+Enter maximizes and restores.
  await page.keyboard.press("Control+Shift+Enter");
  await expect(note).toBeVisible();
  await expect(sidebar(page)).toBeHidden();
  await page.keyboard.press("Control+Shift+Enter");
  await expect(sidebar(page)).toBeVisible();
  await expect(body(page)).toBeVisible();

  // Showing one panel ends maximizing; the others stay hidden.
  await switchOf(page, "Maximize canvas").click();
  await expect(note).toBeVisible();
  await page.keyboard.press("Control+b");
  await expect(note).toHaveCount(0);
  await expect(sidebar(page)).toBeVisible();
  await expect(properties(page)).toHaveCount(0);
  await expect(switchOf(page, "Properties panel")).toHaveAttribute("aria-pressed", "false");

  // A tab of the panel below chosen while maximized opens it and ends maximizing.
  await page.keyboard.press("Control+Shift+Enter");
  await page.getByRole("button", { name: /^Problems/ }).click();
  await expect(note).toHaveCount(0);
  await expect(body(page)).toBeVisible();
  await expect(sidebar(page)).toBeHidden();
});
