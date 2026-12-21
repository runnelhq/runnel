import { expect, test, type Page } from "@playwright/test";

// The lower part of the sidebar while a file loads (E36, #501): after a reload, the tabs
// come back and their file loads; the palette (or the reference) is mounted once and
// does not leave and come back in between. Before, the palette without a file showed
// first, then nothing while the file loaded, then the palette again, and a focus in it
// was lost. With a slow CPU (Chromium) the steps in between take long enough to be seen.

/** Records each panel mounted in the sidebar, in order, from the start of the page. */
async function record(page: Page) {
  await page.addInitScript(() => {
    const w = window as unknown as { __panels: string[] };
    w.__panels = [];
    const seen = new WeakSet<Element>();
    new MutationObserver(() => {
      for (const s of document.querySelectorAll("aside section[aria-label]:not([aria-label=Explorer])")) {
        if (seen.has(s)) continue;
        seen.add(s);
        w.__panels.push(s.getAttribute("aria-label") + (s.getAttribute("aria-busy") ? " (busy)" : ""));
      }
    }).observe(document, { subtree: true, childList: true });
  });
}

const panels = (page: Page) => page.evaluate(() => (window as unknown as { __panels: string[] }).__panels);

async function slow(page: Page, browserName: string) {
  if (browserName !== "chromium") return;
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("Emulation.setCPUThrottlingRate", { rate: 6 });
}

test("the palette is mounted once while a workflow comes back after a reload", async ({ page, browserName }) => {
  await record(page);
  await page.goto("/");
  await page.getByRole("tree").getByText("hello.workflow.yaml", { exact: true }).click();
  await expect(page.getByTestId("node-start")).toBeVisible();

  await slow(page, browserName);
  await page.reload();
  const palette = page.getByRole("region", { name: "Palette" });
  // Focus the search of the palette as soon as it is there, while the file still loads.
  const search = palette.getByRole("textbox", { name: "Search actions" });
  await search.focus();
  await expect(page.getByTestId("node-start")).toBeVisible();
  await expect(palette.getByText("core.log", { exact: true })).toBeVisible();
  await expect(search).toBeFocused();
  // A quiet place until the tabs are back, then the palette: once.
  expect((await panels(page)).filter((p) => p !== "Loading (busy)")).toEqual(["Palette"]);
});

test("the reference keeps its place while project.yaml comes back after a reload", async ({ page, browserName }) => {
  await record(page);
  await page.goto("/");
  await page.getByRole("tree").getByText("project.yaml", { exact: true }).click();
  await expect(page.getByRole("region", { name: "Reference" })).toBeVisible();

  await slow(page, browserName);
  await page.reload();
  await expect(page.getByRole("region", { name: "Reference" }).getByText("Fields", { exact: true }).first()).toBeVisible();
  // No palette in between; the reference may first keep its place while the file loads.
  const seen = await panels(page);
  expect(seen).not.toContain("Palette");
  expect(seen.filter((p) => p !== "Loading (busy)" && p !== "Reference (busy)")).toEqual(["Reference"]);
});
