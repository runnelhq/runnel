import { expect, test } from "@playwright/test";

// Quick open and the search in the project (mockup E28): Ctrl+P with fuzzy search and the recently
// opened files; Ctrl+Shift+F with the tab "Search", its toggles and filter, the jump to a match in
// the YAML view and F4. Against "runnel serve ../examples/hello"; nothing is saved.

test("quick open finds files by letters of name and path", async ({ page }) => {
  await page.goto("/");
  const button = page.getByRole("button", { name: "Go to file" });
  await expect(button).toHaveAttribute("data-tip", "Go to file");
  await expect(button).toHaveAttribute("data-tip-keys", "Ctrl+P");
  await expect(page.getByRole("tree", { name: "Project files" })).toContainText("hello.workflow.yaml");

  // Ctrl+P opens the field with the focus; the letters in order find the file.
  await page.keyboard.press("Control+p");
  const dialog = page.getByRole("dialog", { name: "Go to file" });
  const field = dialog.getByRole("textbox", { name: "Go to file" });
  await expect(field).toBeFocused();
  await expect(button).toHaveAttribute("aria-pressed", "true");
  await field.fill("hlo");
  const options = dialog.getByRole("option");
  await expect(options.first()).toContainText("hello.workflow.yaml");
  await expect(options.first()).toHaveAttribute("aria-selected", "true");
  await expect(dialog).toContainText(/\d+ match(es)? · \d+ files/);
  // A path with "/" searches the folders too.
  await field.fill("trig/morn");
  await expect(options).toHaveCount(1);
  await expect(options.first()).toContainText("morning.trigger.yaml");
  await field.fill("hlo");
  await page.keyboard.press("Enter");
  await expect(dialog).toHaveCount(0);
  await expect(page.getByRole("tab", { name: /hello\.workflow\.yaml/ })).toHaveAttribute("aria-selected", "true");

  // With an empty field: the recently opened files, open ones marked.
  await button.click();
  await expect(dialog).toContainText("Recently opened");
  await expect(options.first()).toContainText("hello.workflow.yaml");
  await expect(options.first()).toContainText("open");
  await field.fill("nothing like this");
  await expect(dialog).toContainText("No file matches");
  await page.keyboard.press("Escape");
  await expect(dialog).toHaveCount(0);

  // The shortcuts are in the overview.
  await page.locator("body").press("?");
  const overview = page.getByRole("dialog", { name: "Keyboard shortcuts" });
  await expect(overview).toContainText("Quick open");
  await expect(overview).toContainText("Search in project");
  await expect(overview).toContainText("Next / previous match");
});

test("the search is shown only once while a file opens and closes", async ({ page }) => {
  // Counts how often the search is on the page after every change of the page.
  await page.addInitScript(() => {
    const w = window as unknown as { most: number };
    w.most = 0;
    new MutationObserver(() => {
      w.most = Math.max(w.most, document.querySelectorAll('[aria-label="Close the search"]').length);
    }).observe(document, { childList: true, subtree: true });
  });
  await page.goto("/");
  const tree = page.getByRole("tree", { name: "Project files" });
  await expect(tree).toContainText("powershell.workflow.yaml");
  await page.keyboard.press("Control+Shift+f");
  const field = page.getByRole("textbox", { name: "Search in project" });
  await expect(field).toBeFocused();

  // The file brings its own panel, which takes over the search; without it, the search stands alone.
  await tree.getByText("powershell.workflow.yaml").click();
  await expect(page.getByRole("region", { name: "Problems and log" })).toBeVisible();
  await expect(field).toHaveCount(1);
  await page.getByRole("button", { name: "Close powershell.workflow.yaml" }).click();
  await expect(page.getByRole("region", { name: "Problems and log" })).toHaveCount(0);
  await expect(field).toHaveCount(1);
  expect(await page.evaluate(() => (window as unknown as { most: number }).most)).toBe(1);
});

test("the search finds text in the project and jumps to a match", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("tree", { name: "Project files" })).toContainText("powershell.workflow.yaml");

  // Ctrl+Shift+F opens the tab "Search" with the focus in its field, also without an open file.
  await page.keyboard.press("Control+Shift+f");
  const field = page.getByRole("textbox", { name: "Search in project" });
  await expect(field).toBeFocused();
  await expect(page.getByRole("button", { name: "Search in project" })).toHaveAttribute("aria-pressed", "true");
  const summary = page.getByTestId("search-summary");
  await field.fill("FOLDER");
  await expect(summary).toContainText(/^\d+ matches in 1 file/);
  const all = Number((await summary.locator("b").first().textContent())?.replace(",", ""));
  expect(all).toBeGreaterThan(3);
  await expect(page.getByTestId("search-count")).toHaveText(String(all));
  const results = page.getByRole("tree", { name: "Search results" });
  await expect(results.getByRole("treeitem", { name: "workflows/powershell.workflow.yaml", exact: true })).toBeVisible();
  await expect(results.locator("mark").first()).toHaveText(/folder/i);

  // Match case: Alt+C presses Aa and finds fewer matches.
  await page.keyboard.press("Alt+c");
  await expect(page.getByRole("button", { name: "Match case" })).toHaveAttribute("aria-pressed", "true");
  await expect(summary).not.toContainText(new RegExp(`^${all} matches`));
  const exact = Number((await summary.locator("b").first().textContent())?.replace(",", ""));
  expect(exact).toBeLessThan(all);
  await page.keyboard.press("Alt+c");
  await expect(summary).toContainText(new RegExp(`^${all} matches`));

  // The filter leaves out files; "!" excludes.
  const filter = page.getByRole("textbox", { name: "Files to include" });
  await filter.fill("!workflows/**");
  await expect(summary).toContainText("No matches");
  await filter.fill("");
  await expect(summary).toContainText(new RegExp(`^${all} matches`));

  // A regular expression that cannot be searched tells why.
  await page.getByRole("button", { name: "Regular expression" }).click();
  await field.fill("FOLDER(");
  await expect(summary.getByRole("alert")).toContainText("invalid regular expression");
  await page.getByRole("button", { name: "Regular expression" }).click();
  await field.fill("FOLDER");
  await expect(summary).toContainText(new RegExp(`^${all} matches`));

  // With the keyboard: Enter and Space fold the matches of a file.
  const found = results.getByRole("treeitem", { name: "workflows/powershell.workflow.yaml", exact: true });
  await found.press("Enter");
  await expect(found).toHaveAttribute("aria-expanded", "false");
  await found.press(" ");
  await expect(found).toHaveAttribute("aria-expanded", "true");

  // A click on a match opens the file in the YAML view with the match selected.
  await results.getByRole("treeitem", { name: /line \d+$/ }).nth(1).click();
  await expect(page.getByRole("tab", { name: /powershell\.workflow\.yaml/ })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByTestId("yaml-editor")).toBeVisible();
  await expect(page.getByTestId("match-flash")).toContainText(`Match 2 of ${all}`);
  await expect(page.getByTestId("file-summary")).toContainText("(6 selected)");
  await expect(results.getByRole("treeitem", { name: /line \d+$/ }).nth(1)).toHaveAttribute("aria-selected", "true");

  // F4 and Shift+F4: the next and the previous match.
  await page.keyboard.press("F4");
  await expect(page.getByTestId("match-flash")).toContainText(`Match 3 of ${all}`);
  await page.keyboard.press("Shift+F4");
  await page.keyboard.press("Shift+F4");
  await expect(page.getByTestId("match-flash")).toContainText(`Match 1 of ${all}`);

  // Collapse all, clear, close.
  await page.getByRole("button", { name: "Collapse all matches" }).click();
  await expect(results.getByRole("treeitem", { name: /line \d+$/ })).toHaveCount(0);
  await page.getByRole("button", { name: "Clear the search" }).click();
  await expect(field).toHaveValue("");
  await expect(page.getByTestId("search-count")).toHaveCount(0);
  await page.getByRole("button", { name: "Close the search" }).click();
  await expect(field).toHaveCount(0);
});
