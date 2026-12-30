import { expect, test, type Page } from "@playwright/test";

// Moving and remembering tabs (mockup E35, design/mockups/e35-tabs.html): dragging within the
// tab bar, Esc, Alt+Shift+← / →, "Move left" / "Move right" in the menu of a tab, the tabs
// and their views after reloading and remembered files that no longer exist. Against
// "runnel serve ../examples/hello"; nothing is saved.

const bar = (page: Page) => page.getByRole("tablist", { name: "Open files" });
const tabs = (page: Page) => bar(page).getByRole("tab");
const tab = (page: Page, name: string) => bar(page).getByRole("tab", { name: new RegExp(`^${name.replace(".", "\\.")}`) });

async function openFiles(page: Page, names: string[]) {
  await page.goto("/");
  for (const name of names) await page.getByRole("tree").getByText(name, { exact: true }).click();
  await expect(tabs(page)).toHaveText(names);
}

/** Presses the mouse on a tab and moves it to x in steps (the drag starts after 4 px). */
async function dragTab(page: Page, name: string, to: { x: number; y: number }) {
  const box = (await tab(page, name).boundingBox())!;
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await page.mouse.down();
  await page.mouse.move(to.x, to.y, { steps: 12 });
}

test("a tab moves by dragging it within the bar", async ({ page }) => {
  await openFiles(page, ["dev.environment.yaml", "prod.environment.yaml", "answer.trigger.yaml", "greet.trigger.yaml"]);
  await tab(page, "dev.environment.yaml").click();
  const prod = (await tab(page, "prod.environment.yaml").boundingBox())!;
  await dragTab(page, "greet.trigger.yaml", { x: prod.x + 8, y: prod.y + prod.height / 2 });
  await expect(page.getByTestId("tab-drop-marker")).toBeVisible();
  await expect(page.getByTestId("tab-drag-ghost")).toContainText("greet.trigger.yaml→ position 2 of 4");
  await expect(page.getByTestId("drag-hint")).toHaveText("Drop to move the tab · Esc cancels");
  await page.mouse.up();
  await expect(tabs(page)).toHaveText(["dev.environment.yaml", "greet.trigger.yaml", "prod.environment.yaml", "answer.trigger.yaml"]);
  // Dragging does not select the tab.
  await expect(tab(page, "dev.environment.yaml")).toHaveAttribute("aria-selected", "true");
  await expect(page.getByTestId("tab-drop-marker")).toHaveCount(0);
  await expect(page.getByTestId("drag-hint")).toHaveCount(0);
  await expect(page.getByTestId("tab-moved")).toHaveText("Moved greet.trigger.yaml to position 2 of 4");

  // A click without moving still selects the tab.
  await tab(page, "answer.trigger.yaml").click();
  await expect(tab(page, "answer.trigger.yaml")).toHaveAttribute("aria-selected", "true");
});

test("Esc and dropping outside the bar change nothing", async ({ page }) => {
  const names = ["dev.environment.yaml", "prod.environment.yaml", "answer.trigger.yaml"];
  await openFiles(page, names);
  const dev = (await tab(page, "dev.environment.yaml").boundingBox())!;
  await dragTab(page, "answer.trigger.yaml", { x: dev.x + 8, y: dev.y + dev.height / 2 });
  await expect(page.getByTestId("tab-drop-marker")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("tab-drop-marker")).toHaveCount(0);
  await expect(page.getByTestId("tab-drag-ghost")).toHaveCount(0);
  await page.mouse.up();
  await expect(tabs(page)).toHaveText(names);

  // Outside the bar there is no marker and dropping changes nothing.
  await dragTab(page, "answer.trigger.yaml", { x: dev.x + 8, y: dev.y + 200 });
  await expect(page.getByTestId("tab-drag-ghost")).toBeVisible();
  await expect(page.getByTestId("tab-drop-marker")).toHaveCount(0);
  await page.mouse.up();
  await expect(tabs(page)).toHaveText(names);
});

test("near an edge with hidden tabs the bar scrolls while dragging", async ({ page }) => {
  await page.setViewportSize({ width: 1000, height: 800 });
  const names = ["dev.environment.yaml", "prod.environment.yaml", "answer.trigger.yaml", "greet.trigger.yaml", "hourly.trigger.yaml", "morning.trigger.yaml", "hello.workflow.yaml", "parallel.workflow.yaml"];
  await openFiles(page, names);
  await tab(page, "dev.environment.yaml").click();
  await expect(page.getByTestId("tabs-edge-right")).toHaveCount(0); // only while dragging
  const box = (await bar(page).boundingBox())!;
  await dragTab(page, "dev.environment.yaml", { x: box.x + box.width - 6, y: box.y + box.height / 2 });
  await expect(page.getByTestId("tabs-edge-right")).toBeVisible();
  await expect.poll(() => bar(page).evaluate((el) => el.scrollLeft)).toBeGreaterThan(100);
  await expect(page.getByTestId("tabs-edge-left")).toBeVisible();
  await page.mouse.up();
  await expect(page.getByTestId("tabs-edge-right")).toHaveCount(0);
  const order = await tabs(page).allTextContents();
  expect(order.indexOf("dev.environment.yaml")).toBeGreaterThan(3);
});

test("Alt+Shift+arrows and the menu move a tab", async ({ page }) => {
  await openFiles(page, ["dev.environment.yaml", "prod.environment.yaml", "answer.trigger.yaml", "greet.trigger.yaml"]);
  await page.keyboard.press("Alt+Shift+ArrowLeft");
  await expect(tabs(page)).toHaveText(["dev.environment.yaml", "prod.environment.yaml", "greet.trigger.yaml", "answer.trigger.yaml"]);
  await page.keyboard.press("Alt+Shift+ArrowLeft");
  await page.keyboard.press("Alt+Shift+ArrowLeft");
  await page.keyboard.press("Alt+Shift+ArrowLeft"); // already first: nothing happens
  await expect(tabs(page)).toHaveText(["greet.trigger.yaml", "dev.environment.yaml", "prod.environment.yaml", "answer.trigger.yaml"]);
  await expect(tab(page, "greet.trigger.yaml")).toHaveAttribute("aria-selected", "true");
  await page.keyboard.press("Alt+Shift+ArrowRight");
  await expect(tabs(page)).toHaveText(["dev.environment.yaml", "greet.trigger.yaml", "prod.environment.yaml", "answer.trigger.yaml"]);

  // The first tab cannot move left, the last not right.
  await tab(page, "dev.environment.yaml").click({ button: "right" });
  let menu = page.getByRole("menu", { name: "Actions for dev.environment.yaml" });
  await expect(menu.getByRole("menuitem", { name: /Move left/ })).toBeDisabled();
  await expect(menu.getByRole("menuitem", { name: /Move left/ })).toContainText("Alt+Shift+←");
  await expect(menu.getByRole("menuitem", { name: /Move right/ })).toContainText("Alt+Shift+→");
  await menu.getByRole("menuitem", { name: /Move right/ }).click();
  await expect(tabs(page)).toHaveText(["greet.trigger.yaml", "dev.environment.yaml", "prod.environment.yaml", "answer.trigger.yaml"]);
  await tab(page, "answer.trigger.yaml").click({ button: "right" });
  menu = page.getByRole("menu", { name: "Actions for answer.trigger.yaml" });
  await expect(menu.getByRole("menuitem", { name: /Move right/ })).toBeDisabled();
  await menu.getByRole("menuitem", { name: /Move left/ }).click();
  await expect(tabs(page)).toHaveText(["greet.trigger.yaml", "dev.environment.yaml", "answer.trigger.yaml", "prod.environment.yaml"]);

  // The tab "Runs" moves like the files.
  await page.getByRole("button", { name: /^Runs/ }).click();
  await expect(tab(page, "Runs")).toHaveAttribute("aria-selected", "true");
  await page.keyboard.press("Alt+Shift+ArrowLeft");
  await expect(tabs(page)).toHaveText(["greet.trigger.yaml", "dev.environment.yaml", "answer.trigger.yaml", "Runs", "prod.environment.yaml"]);
});

test("Alt+Shift+arrows stay with the YAML editor while it has the focus", async ({ page }) => {
  await openFiles(page, ["hello.workflow.yaml", "dev.environment.yaml"]);
  await tab(page, "hello.workflow.yaml").click();
  await page.getByRole("group", { name: "View" }).getByRole("button", { name: "YAML" }).click();
  await page.locator(".cm-content").first().click();
  await page.keyboard.press("Alt+Shift+ArrowRight");
  await expect(tabs(page)).toHaveText(["hello.workflow.yaml", "dev.environment.yaml"]);
});

test("the tabs and their views come back after reloading", async ({ page }) => {
  await openFiles(page, ["hello.workflow.yaml", "parallel.workflow.yaml", "dev.environment.yaml"]);
  await tab(page, "hello.workflow.yaml").click();
  const view = page.getByRole("group", { name: "View" });
  await view.getByRole("button", { name: "YAML" }).click();
  await expect(view.getByRole("button", { name: "YAML" })).toHaveAttribute("aria-pressed", "true");
  await page.keyboard.press("Alt+Shift+ArrowRight");
  await expect(tabs(page)).toHaveText(["parallel.workflow.yaml", "hello.workflow.yaml", "dev.environment.yaml"]);

  await page.reload();
  await expect(tabs(page)).toHaveText(["parallel.workflow.yaml", "hello.workflow.yaml", "dev.environment.yaml"]);
  await expect(tab(page, "hello.workflow.yaml")).toHaveAttribute("aria-selected", "true");
  await expect(view.getByRole("button", { name: "YAML" })).toHaveAttribute("aria-pressed", "true");
  await tab(page, "parallel.workflow.yaml").click();
  await expect(view.getByRole("button", { name: "Canvas" })).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByTestId("reopen-note")).toHaveCount(0);

  // Closing all tabs is remembered too.
  await tab(page, "dev.environment.yaml").click({ button: "right" });
  await page.getByRole("menuitem", { name: "Close all" }).click();
  await page.reload();
  await expect(page.getByRole("tree")).toBeVisible();
  await expect(bar(page)).toHaveCount(0);
});

// One lost request at the start must not cost the tabs: neither the first page, which
// remembers them, nor the second, which opens them again.
for (const [what, path, lostOn] of [
  ["the project of the first page", "projects/current", 1],
  ["the project after reloading", "projects/current", 2],
  ["the files after reloading", "projects/current/tree", 2],
] as const) {
  test(`the tabs come back although one request is lost: ${what}`, async ({ page }) => {
    let load = 1;
    let lost = false;
    await page.route(`**/api/v1/${path}`, async (route) => {
      if (load !== lostOn || lost) return route.continue();
      lost = true;
      await route.abort();
    });
    await openFiles(page, ["hello.workflow.yaml", "dev.environment.yaml"]);
    await page.waitForFunction(() => Object.keys(localStorage).some((k) => k.startsWith("runnel.tabs.") && localStorage.getItem(k)!.includes("dev.environment.yaml")));
    load = 2;
    await page.reload();
    await expect(tabs(page)).toHaveText(["hello.workflow.yaml", "dev.environment.yaml"]);
    await expect(tab(page, "dev.environment.yaml")).toHaveAttribute("aria-selected", "true");
    expect(lost).toBe(true);
  });
}

/** The key of the remembered tabs: a short hash (FNV-1a) of the project folder, as in src/tabmemory.ts. */
function tabsKey(dir: string) {
  let h = 0x811c9dc5;
  for (let i = 0; i < dir.length; i++) {
    h ^= dir.charCodeAt(i);
    h = Math.imul(h, 0x01000193);
  }
  return `runnel.tabs.${(h >>> 0).toString(16).padStart(8, "0")}`;
}

test("remembered files that no longer exist are left out with a note", async ({ page, request }) => {
  const { dir } = (await (await request.get("/api/v1/projects/current")).json()) as { dir: string };
  const value = { v: 1, tabs: [{ path: "environments/dev.environment.yaml" }, { path: "environments/gone.environment.yaml" }, { path: "triggers/greet.trigger.yaml" }], active: "environments/gone.environment.yaml" };
  await page.addInitScript(
    ([key, stored]) => {
      if (sessionStorage.getItem("seeded")) return;
      sessionStorage.setItem("seeded", "1");
      localStorage.setItem(key, stored);
    },
    [tabsKey(dir), JSON.stringify(value)],
  );
  await page.goto("/");
  await expect(tabs(page)).toHaveText(["dev.environment.yaml", "greet.trigger.yaml"]);
  // The neighbour of the missing active tab becomes active.
  await expect(tab(page, "greet.trigger.yaml")).toHaveAttribute("aria-selected", "true");
  const note = page.getByTestId("reopen-note");
  await expect(note).toContainText("1 tab could not be reopened: file no longer exists");
  await expect(note).toHaveAttribute("data-tip", "Not reopened: environments/gone.environment.yaml");
  await note.getByRole("button", { name: "Dismiss" }).click();
  await expect(note).toHaveCount(0);
});
