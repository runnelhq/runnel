import { useCallback, useEffect, useRef, useState } from "react";
import type { View } from "../components/fileview/types";
import { movedPath } from "../files";
import { moveTab, withoutViews, type TabViews } from "../tabmemory";
import { nextActive } from "./tabs";

/**
 * The open tabs with the active one, their views (canvas or YAML, mockup E35) and the files with unsaved changes.
 * Closing a tab with unsaved changes asks first (decision for mockup E6a); with several files, the saved ones close
 * at once and the others ask one after the other (E21). onSaved is called when a file has no unsaved changes any more; changed tells
 * whether it had some before (saved or undone), false when the file was only opened or closed.
 */
export function useTabs(onSaved: (path: string, changed: boolean) => void) {
  const [tabs, setTabs] = useState<string[]>([]);
  const tabsRef = useRef(tabs);
  tabsRef.current = tabs;
  const [active, setActive] = useState<string | null>(null);
  const [views, setViews] = useState<TabViews>({});
  const onView = useCallback((path: string, view: View) => setViews((v) => (v[path] === view ? v : { ...v, [path]: view })), []);
  const [dirty, setDirty] = useState<Set<string>>(new Set());
  // Files with unsaved changes waiting for "Save changes?", one after the other (E21).
  const [closingQueue, setClosingQueue] = useState<string[]>([]);

  // The browser asks before leaving the page while changes are unsaved.
  useEffect(() => {
    if (dirty.size === 0) return;
    const onBeforeUnload = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", onBeforeUnload);
    return () => window.removeEventListener("beforeunload", onBeforeUnload);
  }, [dirty]);
  // The same at once, without waiting for the next render, for onSaved.
  const dirtyNow = useRef(new Set<string>());
  const onDirty = useCallback(
    (path: string, isDirty: boolean) => {
      if (isDirty) dirtyNow.current.add(path);
      else onSaved(path, dirtyNow.current.delete(path));
      setDirty((d) => {
        if (d.has(path) === isDirty) return d;
        const next = new Set(d);
        if (isDirty) next.add(path);
        else next.delete(path);
        return next;
      });
    },
    [onSaved],
  );
  const open = useCallback((path: string) => {
    setTabs((t) => (t.includes(path) ? t : [...t, path]));
    setActive(path);
  }, []);
  // Closes tabs at once; the active one passes to its next neighbour that stays open.
  const closeNow = (paths: string[]) => {
    if (paths.length === 0) return;
    // The latest tabs, also after a save that finished later (Save in "Save changes?").
    const t = tabsRef.current;
    const gone = new Set(paths);
    setTabs((cur) => cur.filter((p) => !gone.has(p)));
    setViews((v) => withoutViews(v, (p) => gone.has(p)));
    setActive((a) => nextActive(t, gone, a));
    paths.forEach((p) => onDirty(p, false));
  };
  const closeMany = (paths: string[]) => {
    closeNow(paths.filter((p) => !dirty.has(p)));
    const ask = paths.filter((p) => dirty.has(p));
    if (ask.length > 0) setClosingQueue((q) => [...q, ...ask.filter((p) => !q.includes(p))]);
  };
  // Tabs of a renamed file or of the files of a renamed folder follow (E11).
  const renamed = (from: string, to: string) => {
    const moved = (p: string) => movedPath(p, from, to);
    setTabs((t) => t.map(moved));
    setActive((a) => (a ? moved(a) : a));
    setViews((v) => Object.fromEntries(Object.entries(v).map(([p, view]) => [moved(p), view])));
  };
  // The tabs of a deleted file or of the files of a deleted folder close without asking.
  const deleted = (path: string) => {
    const gone = tabs.filter((p) => p === path || p.startsWith(path + "/"));
    const rest = tabs.filter((p) => !gone.includes(p));
    gone.forEach((p) => onDirty(p, false));
    setTabs(rest);
    setViews((v) => withoutViews(v, (p) => gone.includes(p)));
    if (active && gone.includes(active)) setActive(rest[0] ?? null);
  };
  const restore = (t: string[], a: string | null, v: TabViews) => {
    setTabs(t);
    setActive(a);
    setViews(v);
  };
  return {
    tabs,
    active,
    setActive,
    views,
    onView,
    dirty,
    onDirty,
    open,
    closeNow,
    closeMany,
    renamed,
    deleted,
    restore,
    move: (path: string, index: number) => setTabs((t) => moveTab(t, path, index)),
    /** The file whose "Save changes?" is open. */
    closing: closingQueue[0] ?? null,
    nextClosing: () => setClosingQueue((q) => q.slice(1)),
    cancelClosing: () => setClosingQueue([]),
  };
}
