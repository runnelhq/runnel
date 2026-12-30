import { useEffect, useEffectEvent, useRef, useState } from "react";
import { modalOpen } from "../components/returnFocus";
import type { Entry } from "../files";
import { isToolTab } from "../runs";
import { loadRecent, rememberRecent } from "../search";
import { matches, matchesChord } from "../shortcuts";
import { loadTabs, restoreTabs, saveTabs, type TabViews } from "../tabmemory";

/** Calls handle with the detail of each custom event of that name on the window. */
export function useWindowEvent<T>(name: string, handle: (detail: T) => void) {
  const onEvent = useEffectEvent((e: Event) => handle((e as CustomEvent<T>).detail));
  useEffect(() => {
    const listener = (e: Event) => onEvent(e);
    window.addEventListener(name, listener);
    return () => window.removeEventListener(name, listener);
  }, [name]);
}

/** The keys of the editor shell (mockups E28, E30); not over a dialog such as "Save changes?". */
export function useShellKeys(keys: {
  quickOpen: () => void;
  search: () => void;
  step: (by: 1 | -1) => void;
  toggleSidebar: () => void;
  toggleBottom: () => void;
  toggleProperties: () => void;
  maximize: () => void;
}) {
  const onKey = useEffectEvent((e: KeyboardEvent) => {
    if (modalOpen()) return;
    if (matches(e, "quickOpen")) keys.quickOpen();
    else if (matches(e, "searchProject")) keys.search();
    else if (matchesChord(e, "F4")) keys.step(1);
    else if (matchesChord(e, "Shift+F4")) keys.step(-1);
    else if (matches(e, "toggleSidebar")) keys.toggleSidebar();
    else if (matches(e, "toggleBottom")) keys.toggleBottom();
    else if (matches(e, "toggleProperties")) keys.toggleProperties();
    else if (matches(e, "maximize")) keys.maximize();
    else return;
    // Ctrl+P would print the page.
    e.preventDefault();
  });
  useEffect(() => {
    const listener = (e: KeyboardEvent) => onKey(e);
    window.addEventListener("keydown", listener);
    return () => window.removeEventListener("keydown", listener);
  }, []);
}

/**
 * The tabs remembered per project (E35): the editor starts with them, without any with the README.md of the project
 * (E17); a file given at the start comes as the active tab. Every change of the tabs, their views or the active tab
 * is remembered, and so are the recently opened files for quick open. All of it waits for the folder of the project
 * (dir); tabs opened before that stay, after the remembered ones.
 */
export function useTabMemory(m: {
  tree: Entry | null;
  dir: string | null;
  files: Set<string>;
  openFirst?: string;
  tabs: string[];
  active: string | null;
  views: TabViews;
  open: (path: string) => void;
  restore: (tabs: string[], active: string | null, views: TabViews) => void;
}) {
  const [memory, setMemory] = useState<string | null>(null);
  const [notReopened, setNotReopened] = useState<string[] | null>(null);
  const [recent, setRecent] = useState<string[]>([]);
  const started = useRef(false);
  // Whether the remembered tabs are back (E36): until then the active tab is not known yet.
  const [restored, setRestored] = useState(false);
  const start = useEffectEvent((tree: Entry, dir: string) => {
    started.current = true;
    setRestored(true);
    const stored = loadTabs(dir);
    const restored = stored ? restoreTabs(stored, (p) => m.files.has(p)) : null;
    if (restored && restored.tabs.length > 0) {
      const opened = m.tabs.filter((p) => !restored.tabs.includes(p));
      m.restore([...restored.tabs, ...opened], m.active ?? restored.active, { ...restored.views, ...m.views });
    }
    if (restored && restored.missing.length > 0) setNotReopened(restored.missing);
    const readme = tree.children?.find((e) => e.type === "file" && e.name.toLowerCase() === "readme.md");
    const first = m.openFirst ?? (restored?.tabs.length || m.tabs.length > 0 ? undefined : readme?.path);
    if (first) m.open(first);
    setMemory(dir);
  });
  const { tree, dir, files, tabs, active, views } = m;
  useEffect(() => {
    if (tree && dir && !started.current) start(tree, dir);
  }, [tree, dir, files]);
  useEffect(() => {
    if (memory) setRecent(loadRecent(memory));
  }, [memory]);
  useEffect(() => {
    if (memory && active && !isToolTab(active)) setRecent(rememberRecent(memory, active));
  }, [memory, active]);
  useEffect(() => {
    if (memory) saveTabs(memory, tabs, views, active);
  }, [memory, tabs, views, active]);
  return { notReopened, dismiss: () => setNotReopened(null), recent, restored };
}
