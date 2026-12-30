import type { Page } from "@playwright/test";
import { expect, test } from "@playwright/test";
import { clipboardText } from "./editor";

// The Windows services of the project (S161, mockup design/mockups/s161-service.html): chip
// in the status bar with the services and commands to copy, section in project.yaml. The
// answer of the server is replaced, since the tests do not run a service. Only read.

const service = (o: object = {}) => ({
  name: "runnel", state: "running", start: "delayed", account: "LocalService", environment: "prod", port: 7300,
  log: "C:\\ProgramData\\runnel\\logs\\runnel.log", startCommand: "runnel service start", stopCommand: "runnel service stop", ...o,
});
const answer = async (page: Page, info: () => object) => {
  await page.route("**/api/v1/services", (route) => route.fulfill({ json: { supported: true, services: [], ...info() } }));
  await page.goto("/");
};

test("shows the service of the project and follows its state", async ({ page }) => {
  let info: object = { services: [service()] };
  await answer(page, () => info);
  const chip = page.getByTestId("services-chip");
  await expect(chip).toHaveText("●Service running");
  await chip.click();
  const card = page.getByRole("dialog", { name: "Windows service of this project" });
  await expect(card.getByRole("term")).toHaveText(["Account", "Start", "Environment", "Port", "Log"]);
  await expect(card).toContainText("automatic, delayed");
  await expect(card).toContainText("console opened “as administrator”");
  await expect(card.getByTestId("services-hint")).toBeHidden();
  await card.getByRole("button", { name: "Copy the command: Stop" }).click();
  await expect(card.getByRole("button", { name: "Copied" })).toBeVisible();
  expect(await clipboardText(page)).toBe("runnel service stop");

  // Stopped in a console meanwhile: seen when the window gets the focus back.
  info = { services: [service({ state: "stopped" })], triggers: "none" };
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect(chip).toHaveText("■Service stopped");
  await expect(card.getByTestId("services-hint")).toContainText("No triggers run now: the service is stopped, and they are off in this editor.");
  await expect(card).toContainText("runnel service start");
  await page.keyboard.press("Escape");
  await expect(card).toBeHidden();
});

test("warns about triggers that run twice and shows several services", async ({ page }) => {
  let info: object = { services: [service()], triggers: "twice" };
  await answer(page, () => info);
  const chip = page.getByTestId("services-chip");
  await expect(chip).toHaveText("⚠Triggers run twice");
  await chip.click();
  await expect(page.getByTestId("services-hint")).toContainText("Restart the editor with runnel serve --no-triggers.");

  info = { services: [service({ name: "orders" }), service({ name: "orders-test", state: "stopped", start: "manual", environment: undefined })] };
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect(chip).toHaveText("■1 of 2 services running");
  await expect(page.getByRole("dialog", { name: "Windows services of this project" }).getByTestId("service")).toHaveCount(2);
});

test("project.yaml shows how to set up a service, then the service", async ({ page }) => {
  let info: object = { install: "runnel service install --environment prod D:\\flows\\orders", start: "runnel service start" };
  await answer(page, () => info);
  await page.getByRole("tree").getByText("project.yaml", { exact: true }).click();
  const section = page.getByRole("region", { name: "Windows service" });
  await expect(section).toContainText("No Windows service runs this project.");
  await expect(section).toContainText("runnel service install --environment prod D:\\flows\\orders");
  await expect(page.getByTestId("services-chip")).toBeHidden();

  info = { services: [service()] };
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect(section.getByTestId("service")).toContainText("LocalService");
  await expect(section).not.toContainText("No Windows service");
});

test("shows nothing about services on other systems", async ({ page }) => {
  await page.route("**/api/v1/services", (route) => route.fulfill({ json: { supported: false, services: [] } }));
  const loaded = page.waitForResponse("**/api/v1/services");
  await page.goto("/");
  await loaded;
  await page.getByRole("tree").getByText("project.yaml", { exact: true }).click();
  await expect(page.getByRole("region", { name: "Run history" })).toBeVisible();
  await expect(page.getByRole("region", { name: "Windows service" })).toBeHidden();
  await expect(page.getByTestId("services-chip")).toBeHidden();
});
