import { expect, test } from "./copy";

// A closed dialog gives the focus back to where it was (WAI-ARIA dialog pattern), so the
// keyboard goes on there; against the server on a copy of examples/hello (e2e/copy.ts).

test("a closed dialog gives the focus back", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("tree").getByText("parallel.workflow.yaml", { exact: true }).click();
  await expect(page.getByTestId("node-fetch-b")).toBeVisible();
  const run = page.getByRole("button", { name: "Run", exact: true });

  // The run dialog (Dialog), closed with Escape and with its button.
  await run.click();
  const dialog = page.getByRole("dialog", { name: "Run parallel.workflow.yaml" });
  await expect(dialog.getByLabel("Environment")).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(dialog).toHaveCount(0);
  await expect(run).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(dialog).toBeVisible();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toHaveCount(0);
  await expect(run).toBeFocused();

  // A dialog of its own (the keyboard shortcuts).
  await page.keyboard.press("?");
  const shortcuts = page.getByRole("dialog", { name: "Keyboard shortcuts" });
  await expect(shortcuts).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(shortcuts).toHaveCount(0);
  await expect(run).toBeFocused();
});
