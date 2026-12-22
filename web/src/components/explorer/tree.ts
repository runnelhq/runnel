import { useState } from "react";
import { isTest, type Entry, type NewKind, type Reference } from "../../files";

/** A name being typed in the tree: for a new file or folder in dir, or to rename path. */
export type Editing = { create: NewKind; dir: string } | { rename: Entry };

export type Menu = { x: number; y: number; entry: Entry | null };

/** A rename or move waiting for the answer to "Update the references?" (mockup E12). */
export type Moving = { from: string; to: string; refs: Reference[]; chosen: Set<number>; rename: boolean };

/** A file or folder being dragged, and the folder it would be dropped into ("" = project). */
export type Drag = { entry: Entry; over: string | null; x: number; y: number };

/**
 * Folders shown open: those the user opened or closed are kept per project in the
 * browser; the others are open on the top level of the project only, so that plugins
 * (program, licence …) and deeper folders do not fill the tree.
 */
export interface Folders {
  isOpen: (path: string) => boolean;
  setOpen: (path: string, open: boolean) => void;
  /** Closes every folder (top: the folders of the top level): only they are visible. */
  collapseAll: (top: string[]) => void;
}

export function useFolders(project: string | undefined): Folders {
  const key = `runnel.explorer.${project ?? ""}`;
  const [state, setState] = useState<{ key: string; open: Record<string, boolean> }>(() => ({ key, open: storedFolders(key) }));
  const open = state.key === key ? state.open : storedFolders(key); // another project
  // Several rows may change at once (e.g. "Reveal in explorer"): each change applies to
  // the latest state.
  const update = (change: (open: Record<string, boolean>) => Record<string, boolean>) =>
    setState((prev) => {
      const next = change(prev.key === key ? prev.open : storedFolders(key));
      try {
        localStorage.setItem(key, JSON.stringify(next));
      } catch {
        // storage blocked: the folders stay as they are for this page
      }
      return { key, open: next };
    });
  return {
    isOpen: (path) => open[path] ?? !path.includes("/"),
    setOpen: (path, v) => {
      if ((open[path] ?? !path.includes("/")) !== v) update((o) => ({ ...o, [path]: v }));
    },
    collapseAll: (top) => update(() => Object.fromEntries(top.map((p) => [p, false]))),
  };
}

export function storedFolders(key: string): Record<string, boolean> {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(key) ?? "{}");
    if (v && typeof v === "object" && !Array.isArray(v)) return Object.fromEntries(Object.entries(v).filter(([, b]) => typeof b === "boolean"));
  } catch {
    // nothing stored, storage blocked or not JSON
  }
  return {};
}

export const parentOf = (path: string) => (path.includes("/") ? path.slice(0, path.lastIndexOf("/")) : "");
export const baseName = (path: string) => path.slice(path.lastIndexOf("/") + 1);

/** All entries below e, depth first. */
export function flatten(e: Entry | null): Entry[] {
  if (!e) return [];
  return (e.children ?? []).flatMap((c) => [c, ...flatten(c)]);
}

export /** The test files in a folder and its subfolders, sorted. */
function testsIn(dir: Entry): string[] {
  const out: string[] = [];
  const walk = (e: Entry) => (e.type === "dir" ? e.children?.forEach(walk) : isTest(e.path) && out.push(e.path));
  walk(dir);
  return out.sort();
}

/** Orders paths by their segments: a folder before the folders inside it. */
export const segments = (a: string, b: string) => {
  const x = a.split("/");
  const y = b.split("/");
  for (let i = 0; i < Math.min(x.length, y.length); i++) if (x[i] !== y[i]) return x[i] < y[i] ? -1 : 1;
  return x.length - y.length;
};

/** How a row of the tree behaves: a folder, a plugin folder with the file it opens, a binary file, where a dropped row goes. */
export function entryInfo(entry: Entry): { isDir: boolean; isPluginDir: boolean; pluginFile: string | null; binary: boolean; dropDir: string } {
  const isDir = entry.type === "dir";
  // A plugin folder (<name> with a <name>.plugin.yaml, anywhere; ADR 0032) opens the overview
  // of its plugin; its chevron opens the folder.
  const isPluginDir = isDir && !!entry.children?.some((c) => c.type === "file" && c.name === `${entry.name}.plugin.yaml`);
  return {
    isDir,
    isPluginDir,
    pluginFile: isPluginDir ? `${entry.path}/${entry.name}.plugin.yaml` : null,
    // Binary files (programs, archives, databases) stay in the tree but do not open.
    binary: !isDir && entry.kind === "binary",
    // A row dropped on a file goes into the folder of that file.
    dropDir: isDir ? entry.path : parentOf(entry.path),
  };
}

/** The folder a dragged entry can be dropped into, or null (its own folder, itself or a folder inside it). */
export function dropTarget(entry: Entry, dir: string): string | null {
  return dir === parentOf(entry.path) || dir === entry.path || dir.startsWith(entry.path + "/") ? null : dir;
}

/** A visible row of the tree with the folder it lies in ("" = project). */
export interface TreeRow {
  entry: Entry;
  parent: string;
}

/** The rows shown, from top to bottom: the entries of open folders follow their folder. */
export function visibleRows(entries: Entry[], isOpen: (path: string) => boolean, parent = ""): TreeRow[] {
  return entries.flatMap((entry) => [
    { entry, parent },
    ...(entry.type === "dir" && isOpen(entry.path) ? visibleRows(entry.children ?? [], isOpen, entry.path) : []),
  ]);
}

/**
 * What a key does in the tree from the row path (mockup E54, WAI-ARIA tree): go to another
 * row, open or close the folder; null for other keys.
 */
export function treeKey(key: string, path: string, rows: TreeRow[], isOpen: (path: string) => boolean): { go: string } | { open: boolean } | "stay" | null {
  const at = rows.findIndex((r) => r.entry.path === path);
  if (at < 0) return null;
  const { entry, parent } = rows[at];
  const go = (row: TreeRow | undefined) => (row ? { go: row.entry.path } : "stay");
  switch (key) {
    case "ArrowDown":
      return go(rows[at + 1]);
    case "ArrowUp":
      return go(rows[at - 1]);
    case "Home":
      return go(rows[0]);
    case "End":
      return go(rows[rows.length - 1]);
    case "ArrowRight":
      if (entry.type !== "dir") return "stay";
      if (!isOpen(path)) return { open: true };
      return rows[at + 1]?.parent === path ? go(rows[at + 1]) : "stay";
    case "ArrowLeft":
      if (entry.type === "dir" && isOpen(path)) return { open: false };
      return parent ? { go: parent } : "stay";
    default:
      return null;
  }
}
