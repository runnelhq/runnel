import { expect, test } from "@playwright/test";
import { chooseTheme, clipboardText, openMore } from "./editor";

test("shows the project and the connection state", async ({ page }) => {
  await page.goto("/");
  await expect(page).toHaveTitle("Runnel");
  // The project looks like an open file: its folder in the tooltip and "Copy project path" (mockup E58).
  const project = page.getByTestId("project");
  await expect(project).toHaveText("hello");
  const folder = await project.getByText("hello", { exact: true }).getAttribute("data-tip");
  expect(folder).toMatch(/[\\/]/);
  await project.getByRole("button", { name: "Copy project path" }).click();
  await expect(project.getByRole("button", { name: "Copied" })).toBeVisible();
  expect(await clipboardText(page)).toBe(folder);
  await expect(page.getByTestId("connection")).toHaveText("● Connected");
  await expect(page.getByText(/^Runnel (v|dev)/)).toBeVisible();
});

test("switches and remembers the theme", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "light" });
  await page.goto("/");
  const html = page.locator("html");
  const choice = (name: string) => page.getByRole("menu", { name: "More" }).getByRole("menuitemradio", { name });
  await openMore(page);
  await expect(choice("System")).toBeChecked();
  await page.keyboard.press("Escape");
  await expect(html).toHaveAttribute("data-theme", "light");

  // "System" follows the operating system setting.
  await page.emulateMedia({ colorScheme: "dark" });
  await expect(html).toHaveAttribute("data-theme", "dark");

  await chooseTheme(page, "Light");
  await expect(html).toHaveAttribute("data-theme", "light");
  await page.reload();
  await expect(html).toHaveAttribute("data-theme", "light");
  await openMore(page);
  await expect(choice("Light")).toBeChecked();
  await expect(choice("System")).not.toBeChecked();
});

test("the menu of the header works with the keyboard and closes", async ({ page }) => {
  await page.goto("/");
  const more = page.getByRole("banner").getByRole("button", { name: "More", exact: true });
  const menu = page.getByRole("menu", { name: "More" });
  await more.focus();
  await page.keyboard.press("Enter");
  await expect(more).toHaveAttribute("aria-expanded", "true");
  await expect(menu.getByRole("menuitem", { name: "Maximize canvas" })).toBeFocused();
  await page.keyboard.press("ArrowUp");
  await expect(menu.getByRole("menuitemradio", { name: "Dark" })).toBeFocused();
  // Esc closes it and the focus is back.
  await page.keyboard.press("Escape");
  await expect(menu).toHaveCount(0);
  await expect(more).toBeFocused();
  // So does another click on the button, and one beside the menu.
  await more.click();
  await expect(menu).toBeVisible();
  await more.click();
  await expect(menu).toHaveCount(0);
  await more.click();
  await page.mouse.click(5, 400);
  await expect(menu).toHaveCount(0);
});

test("reports a lost connection", async ({ page }) => {
  await page.route("**/api/v1/events", (route) => route.abort());
  await page.goto("/");
  await expect(page.getByTestId("connection")).toHaveText("⚠ Disconnected");
  await expect(page.getByRole("alert")).toContainText("Connection to the Runnel server lost.");
});

test("uses the design tokens and the embedded fonts", async ({ page }) => {
  await page.goto("/");
  // The editor renders after the project status (R10); only then does the page use, and load, Inter.
  await expect(page.getByRole("tree")).toBeVisible();
  const font = await page.evaluate(() => getComputedStyle(document.body).fontFamily);
  expect(font).toContain("Inter");
  await page.evaluate(() => document.fonts.ready);
  expect(await page.evaluate(() => document.fonts.check('13px "Inter"'))).toBe(true);
});

test("the tab bar has no scroll bar; the line between explorer and palette can be moved", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("tree").getByText("hello.workflow.yaml").click();
  const tabs = page.getByRole("tablist", { name: "Open files" });
  await expect(page.getByRole("tab")).toHaveCount(1);
  await expect(page.getByText("Drag an action onto the canvas")).toBeVisible();
  expect(await tabs.evaluate((el) => el.scrollHeight <= el.clientHeight)).toBe(true);

  const pane = page.getByTestId("explorer-pane");
  const palette = page.getByRole("region", { name: "Palette" });
  const split = page.getByRole("separator", { name: "Resize explorer and palette" });
  // Start from the smallest explorer, so that the drag has room however many files the example has.
  const initial = (await pane.boundingBox())!;
  await split.focus();
  await page.keyboard.press("Home");
  await expect(pane).toHaveJSProperty("offsetHeight", 120);
  const before = (await pane.boundingBox())!;
  const paletteBefore = (await palette.boundingBox())!;
  const handle = (await split.boundingBox())!;
  await page.mouse.move(handle.x + 40, handle.y + handle.height / 2);
  await page.mouse.down();
  await page.mouse.move(handle.x + 40, handle.y + 100, { steps: 5 });
  await page.mouse.up();
  const after = (await pane.boundingBox())!;
  expect(Math.round(after.height - before.height)).toBeGreaterThan(80);
  expect((await palette.boundingBox())!.height).toBeLessThan(paletteBefore.height - 80);

  // The height is remembered; the keyboard moves the line too; a double-click restores the default.
  await page.reload();
  await expect(pane).toHaveJSProperty("offsetHeight", Math.round(after.height));
  // The tab is restored (E35); until its file is loaded the palette, and with it the line, is
  // shown anew, which would take the focus away from the line.
  await expect(page.getByText("Drag an action onto the canvas")).toBeVisible();
  await split.focus();
  await page.keyboard.press("ArrowUp");
  await expect(pane).toHaveJSProperty("offsetHeight", Math.round(after.height) - 16);
  await split.dblclick();
  await expect.poll(async () => Math.round((await pane.boundingBox())!.height)).toBe(Math.round(initial.height));
});
