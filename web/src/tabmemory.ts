import type { View } from "./components/fileview/types";
import { runsTab } from "./runs";

/**
 * Remembered tabs (mockup E35, design/mockups/e35-tabs.html): the open tabs, their order, the
 * active tab and the view of each tab are kept in the browser, per project, because every
 * project can run under the same address. Neither the zoom nor unsaved changes are kept.
 */

/** The view of each open tab (canvas or YAML), by path. */
export type TabViews = Record<string, View>;
type Stored = { v: 1; tabs: { path: string; view?: View }[]; active: string | null };

/** At most this many tabs are remembered: the first ones, the active one always. */
export const maxRememberedTabs = 50;

/** The key in localStorage: "runnel.tabs." and a short hash (FNV-1a, 32 bit) of the project folder. */
export function tabsKey(dir: string): string {
  let h = 0x811c9dc5;
  for (let i = 0; i < dir.length; i++) {
    h ^= dir.charCodeAt(i);
    h = Math.imul(h, 0x01000193);
  }
  return `runnel.tabs.${(h >>> 0).toString(16).padStart(8, "0")}`;
}

/** The remembered tabs of the project, or null: nothing remembered, storage blocked or not readable. */
export function loadTabs(dir: string): Stored | null {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(tabsKey(dir)) ?? "null");
    if (!v || typeof v !== "object") return null;
    const s = v as { v?: unknown; tabs?: unknown; active?: unknown };
    if (s.v !== 1 || !Array.isArray(s.tabs)) return null;
    const tabs: Stored["tabs"] = [];
    for (const t of s.tabs as { path?: unknown; view?: unknown }[]) {
      if (!t || typeof t.path !== "string" || tabs.some((x) => x.path === t.path)) continue;
      tabs.push(t.view === "canvas" || t.view === "yaml" ? { path: t.path, view: t.view } : { path: t.path });
    }
    return { v: 1, tabs, active: typeof s.active === "string" ? s.active : null };
  } catch {
    return null;
  }
}

/** Remembers the tabs; the last window that changes its tabs wins. */
export function saveTabs(dir: string, tabs: string[], views: TabViews, active: string | null): void {
  let kept = tabs.slice(0, maxRememberedTabs);
  if (active && tabs.includes(active) && !kept.includes(active)) kept = [...kept.slice(0, maxRememberedTabs - 1), active];
  const value: Stored = { v: 1, tabs: kept.map((path) => (views[path] ? { path, view: views[path] } : { path })), active };
  try {
    localStorage.setItem(tabsKey(dir), JSON.stringify(value));
  } catch {
    // storage blocked or full: the tabs are not remembered
  }
}

/**
 * The remembered tabs that can be opened again: files that no longer exist are left out
 * (missing); if the active one is missing, its next neighbour becomes active (as when closing).
 */
export function restoreTabs(stored: Stored, exists: (path: string) => boolean) {
  const all = stored.tabs.map((t) => t.path);
  const tabs = all.filter((p) => p === runsTab || exists(p));
  const missing = all.filter((p) => !tabs.includes(p));
  const views: TabViews = Object.fromEntries(stored.tabs.filter((t) => t.view && tabs.includes(t.path)).map((t) => [t.path, t.view!]));
  let active = stored.active && tabs.includes(stored.active) ? stored.active : null;
  if (!active) {
    const i = stored.active ? all.indexOf(stored.active) : -1;
    active = i < 0 ? (tabs[0] ?? null) : (all.slice(i + 1).find((p) => tabs.includes(p)) ?? all.slice(0, i).reverse().find((p) => tabs.includes(p)) ?? null);
  }
  return { tabs, active, views, missing };
}

/** The tabs with path moved to index (0 is the first place). */
export function moveTab(tabs: string[], path: string, index: number): string[] {
  const from = tabs.indexOf(path);
  if (from < 0 || index === from || index < 0 || index >= tabs.length) return tabs;
  const rest = tabs.filter((p) => p !== path);
  return [...rest.slice(0, index), path, ...rest.slice(index)];
}

/** The views without those of the given tabs (closed or deleted). */
export function withoutViews(views: TabViews, gone: (path: string) => boolean): TabViews {
  return Object.keys(views).some(gone) ? Object.fromEntries(Object.entries(views).filter(([p]) => !gone(p))) : views;
}
