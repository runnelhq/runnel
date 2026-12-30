import { expect, test } from "@playwright/test";
import { clipboardText } from "./editor";

// Explorer, tabs and the read-only file view (mockup design/mockups/e4-editor-shell.html)
// against "runnel serve ../examples/hello". The tests do not change any file.

test("the explorer shows the project tree", async ({ page }) => {
  await page.goto("/");
  const tree = page.getByRole("tree", { name: "Project files" });
  for (const name of ["environments", "dev.environment.yaml", "prod.environment.yaml", "workflows", "hello.workflow.yaml", "project.yaml"]) {
    await expect(tree.getByText(name, { exact: true })).toBeVisible();
  }
  // Folders come first and can be collapsed.
  await expect(tree.getByRole("treeitem").first()).toContainText("environments");
  await tree.getByText("environments", { exact: true }).click();
  await expect(tree.getByText("dev.environment.yaml", { exact: true })).toBeHidden();
  await expect(page.getByText("No file open")).toBeVisible();
});

test("opens files in tabs and shows them as highlighted YAML", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("tree").getByText("hello.workflow.yaml").click();
  // Workflows open as canvas (E5); this test is about the YAML view.
  await page.getByRole("button", { name: "YAML", exact: true }).click();

  await expect(page.getByRole("tab", { name: /hello\.workflow\.yaml/ })).toHaveAttribute("aria-selected", "true");
  // Workflows have the compact file bar in every view: the path in the tooltip, no kind badge.
  await expect(page.getByTestId("crumbs")).toHaveText("hello.workflow.yaml");
  await expect(page.getByTestId("crumbs")).toHaveAttribute("data-tip", "workflows/hello.workflow.yaml");
  await expect(page.getByRole("button", { name: "Copy path" })).toBeVisible();
  // Workflows are edited in the YAML view too (E9): no "Read-only", highlighted as before.
  await expect(page.getByText("Read-only")).toHaveCount(0);
  const code = page.getByTestId("yaml-editor");
  await expect(code).toContainText("apiVersion: runnel/v1");
  await expect(code.locator(".ry-key", { hasText: "apiVersion" })).toBeVisible();
  await expect(code.locator(".ry-comment").first()).toContainText("# A small, valid workflow");
  await expect(code.locator(".ry-var", { hasText: "${GREETING}" }).first()).toBeVisible();
  await expect(page.getByTestId("file-summary")).toHaveText(/^YAML · UTF-8 · \d+ lines$/);

  // A second file opens a second tab; the explorer marks the active file.
  await page.getByRole("tree").getByText("dev.environment.yaml").click();
  await expect(page.getByRole("tab")).toHaveCount(2);
  // The same file bar for every kind (E48): the name with the path in its tooltip.
  await expect(page.getByTestId("crumbs")).toHaveText("dev.environment.yaml");
  await expect(page.getByTestId("crumbs")).toHaveAttribute("data-tip", "environments/dev.environment.yaml");
  await expect(page.getByTestId("crumbs")).toHaveAttribute("data-kind", "Environment");
  await expect(page.getByRole("button", { name: "Copy path" })).toBeVisible();
  // Environments open as a form (E20b) and are edited in the YAML view as well (E10).
  await expect(page.getByText("Read-only")).toHaveCount(0);
  await page.getByRole("button", { name: "YAML", exact: true }).click();
  await expect(page.getByTestId("yaml-editor")).toContainText("kind: Environment");
  await expect(page.getByRole("treeitem", { name: "dev.environment.yaml" })).toHaveAttribute("aria-selected", "true");

  // Opening an open file again only switches tabs.
  await page.getByRole("tab", { name: /hello\.workflow\.yaml/ }).click();
  await page.getByRole("tree").getByText("hello.workflow.yaml").click();
  await expect(page.getByRole("tab")).toHaveCount(2);

  // Closing the active tab activates its neighbour; closing the last shows the empty state.
  await page.getByRole("button", { name: "Close hello.workflow.yaml" }).click();
  await expect(page.getByRole("tab")).toHaveCount(1);
  await expect(page.getByTestId("crumbs")).toHaveText("dev.environment.yaml");
  await page.getByRole("button", { name: "Close dev.environment.yaml" }).click();
  await expect(page.getByText("No file open")).toBeVisible();
  await expect(page.getByTestId("file-summary")).toHaveCount(0);
});

test("copies the full file path", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("tree").getByText("project.yaml").click();
  await page.getByRole("button", { name: "Copy path" }).click();
  await expect(page.getByRole("button", { name: "Copied" })).toBeVisible();
  await expect.poll(() => clipboardText(page)).toMatch(/examples[\\/]hello[\\/]project\.yaml$/);
});

test("copies no path before the folder of the project is known", async ({ page }) => {
  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  await page.route("**/api/v1/projects/current", async (route) => {
    await held;
    await route.continue();
  });
  await page.goto("/");
  await page.getByRole("tree").getByText("project.yaml").click();
  await expect(page.getByRole("button", { name: "Copy path" })).toBeDisabled();
  await page.getByRole("tab", { name: "project.yaml" }).click({ button: "right" });
  await expect(page.getByRole("menuitem", { name: "Copy path" })).toBeDisabled();
  await page.keyboard.press("Escape");
  release();
  await expect(page.getByRole("button", { name: "Copy path" })).toBeEnabled();
});

test("reports a file that no longer exists", async ({ page }) => {
  await page.goto("/");
  await page.route("**/api/v1/files/workflows/collector.workflow.yaml", (route) =>
    route.fulfill({ status: 404, contentType: "application/json", body: '{"error":"file not found"}' }),
  );
  await page.getByRole("tree").getByText("collector.workflow.yaml").click();
  const alert = page.getByRole("alert");
  await expect(alert).toContainText("File not found");
  await expect(alert).toContainText("workflows/collector.workflow.yaml no longer exists");
  await expect(alert.getByRole("button", { name: "Reload explorer" })).toBeVisible();
});

test("shows files saved as UTF-16 (Notepad \"Unicode\")", async ({ page }) => {
  const text = "kind: Environment\ndescription: dev\n# Grüße\n";
  const body = Buffer.concat([Buffer.from([0xff, 0xfe]), Buffer.from(text, "utf16le")]);
  await page.route("**/api/v1/files/environments/dev.environment.yaml", (route) =>
    route.fulfill({ status: 200, contentType: "application/yaml", body }),
  );
  await page.goto("/");
  await page.getByRole("tree").getByText("dev.environment.yaml").click();
  await page.getByRole("button", { name: "YAML", exact: true }).click();
  await expect(page.getByTestId("yaml-editor")).toContainText("# Grüße");
  await expect(page.getByTestId("file-summary")).toHaveText("YAML · UTF-16 LE · 3 lines");
});

test("works with files while the connection is lost", async ({ page }) => {
  // Without the event stream the editor shows the banner, but files can still be read.
  await page.route("**/api/v1/events", (route) => route.abort());
  await page.goto("/");
  await expect(page.getByRole("alert")).toContainText("Connection to the Runnel server lost.");
  await page.getByRole("tree").getByText("hello.workflow.yaml").click();
  await expect(page.getByTestId("node-greet")).toBeVisible();
  await expect(page.getByTestId("connection")).toHaveText("⚠ Disconnected");
});

// Many open files (fix of the tab bar): the tabs get narrower first, then the bar scrolls
// without a visible scrollbar; the wheel scrolls it sideways, the active tab stays in view
// and a fade shows the hidden tabs.
test("keeps many tabs usable without a scrollbar", async ({ page }) => {
  await page.setViewportSize({ width: 1000, height: 800 });
  await page.goto("/");
  const tree = page.getByRole("tree");
  const names = ["dev.environment.yaml", "prod.environment.yaml", "answer.trigger.yaml", "greet.trigger.yaml", "hourly.trigger.yaml", "morning.trigger.yaml", "answer.workflow.yaml", "collector.workflow.yaml", "hello.workflow.yaml", "parallel.workflow.yaml", "project.yaml"];
  for (const name of names) await tree.getByText(name, { exact: true }).click();
  const bar = page.getByRole("tablist", { name: "Open files" });
  await expect(bar.getByRole("tab")).toHaveCount(names.length);
  const size = () => bar.evaluate((el: HTMLElement) => ({ scroll: el.scrollWidth, client: el.clientWidth, height: el.offsetHeight - el.clientHeight, left: el.scrollLeft }));
  // More tabs than fit, but no scrollbar takes height from the bar.
  const s = await size();
  expect(s.scroll).toBeGreaterThan(s.client);
  expect(s.height).toBe(0);
  // The last opened (active) tab is in view; on the left more tabs are hidden.
  const active = bar.getByRole("tab", { name: /project\.yaml/ });
  await expect(active).toHaveAttribute("aria-selected", "true");
  await expect(active).toBeInViewport({ ratio: 1 });
  await expect(page.getByTestId("tabs-more-left")).toBeVisible();
  // The wheel scrolls the bar sideways.
  await bar.hover();
  await page.mouse.wheel(0, -2000);
  await expect.poll(async () => (await size()).left).toBe(0);
  await expect(page.getByTestId("tabs-more-left")).toHaveCount(0);
  await expect(page.getByTestId("tabs-more-right")).toBeVisible();
  // Choosing a hidden file in the explorer brings its tab into view.
  await tree.getByText("parallel.workflow.yaml", { exact: true }).click();
  await expect(bar.getByRole("tab", { name: /parallel\.workflow\.yaml/ })).toBeInViewport({ ratio: 1 });
});
