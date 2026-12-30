import { expect, test } from "@playwright/test";

// Triggers off in this editor (mockup E37, design/mockups/e37-triggers-off.html): the
// server was started with --no-triggers next to the Windows service. The form shows a
// note instead of the next run, the explorer a pause symbol at the type, the status bar
// a chip with the explanation. Against examples/hello, only read.
test.use({ baseURL: "http://127.0.0.1:7390" });

test("shows that triggers are off in the form, the explorer and the status bar", async ({ page }) => {
  await page.goto("/");
  const tree = page.getByRole("tree");
  // The scheduler loads the triggers shortly after the start; the explorer follows on reload.
  await expect(async () => {
    await page.reload();
    await expect(tree.getByTestId("trigger-off-tag").first()).toBeVisible({ timeout: 1_000 });
  }).toPass();
  await expect(tree.getByRole("treeitem", { name: "morning.trigger.yaml" }).getByTestId("trigger-off-tag")).toHaveText("cron");
  await expect(tree.getByRole("treeitem", { name: "morning.trigger.yaml" }).getByTestId("trigger-off-tag")).toHaveAttribute("data-tip", "Triggers are off in this editor");

  // A schedule: the note instead of "Next run …".
  await tree.getByText("morning.trigger.yaml", { exact: true }).click();
  const form = page.getByTestId("trigger-form");
  const state = form.getByTestId("trigger-state");
  await expect(state).toContainText("Triggers are off in this editor.");
  await expect(state).toContainText("starts this trigger at its times and picks up saved changes without a restart");
  await expect(state).toContainText("runnel serve --no-triggers");
  await expect(state).not.toContainText("Next run");

  // The chip in the status bar opens the explanation; Esc closes it.
  const chip = page.getByTestId("triggers-off");
  await expect(chip).toHaveText("Triggers off");
  await chip.click();
  const explanation = page.getByRole("dialog", { name: "Triggers are off" });
  await expect(explanation).toContainText("They start no runs here, and HTTP triggers get no listener.");
  await expect(explanation).toContainText("To run the triggers here instead, restart without --no-triggers.");
  await page.keyboard.press("Escape");
  await expect(explanation).toBeHidden();
  // "Why?" in the note opens it as well.
  await state.getByRole("button", { name: "Why?" }).click();
  await expect(explanation).toBeVisible();
  await page.mouse.click(5, 5);
  await expect(explanation).toBeHidden();

  // An HTTP trigger: no listener here; the address names the listener of the service.
  await tree.getByText("answer.trigger.yaml", { exact: true }).click();
  await expect(form.getByTestId("trigger-state")).toContainText("This editor opens no listener");
  await expect(form.getByTestId("trigger-address")).toContainText("<listener of the service>");
  await expect(form).toContainText("The listener is set where the triggers run (runnel service install --triggers)");
});
