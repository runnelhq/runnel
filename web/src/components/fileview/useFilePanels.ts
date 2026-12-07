import { useCallback, useEffect, useRef } from "react";
import { usePanelsContext } from "../../panels";
import { useProjectSearch } from "../../search";
import type { BottomTab } from "../BottomPanel";

/** Whether the properties are shown (for all files, mockup E30) and how to show or hide them. */
export function useProperties() {
  const panels = usePanelsContext();
  const showProperties = panels?.showProperties;
  const hideProperties = panels?.hideProperties;
  const setPanel = useCallback((show: boolean) => (show ? showProperties?.() : hideProperties?.()), [showProperties, hideProperties]);
  return { panel: panels?.properties ?? true, setPanel };
}

/**
 * The panels of a file in the layout of the editor (mockup E30): whether the properties are shown
 * (shared by all files, per browser), what the file reports to the switches in the header and the
 * requests of Ctrl+J for its panel below, which opens the tab shown last (at first Problems).
 */
export function useFilePanels(opts: {
  path: string;
  active: boolean;
  /** The file has a panel below (Problems, Log …); other files show only the search. */
  hasPanel: boolean;
  /** The properties belong to what is shown now (the canvas of a workflow or pipeline). */
  properties: boolean;
  bottomTab: BottomTab | null;
  setBottomTab: (tab: BottomTab | null) => void;
  /** Tabs that can be shown again; others give way to Problems. */
  available: (tab: BottomTab) => boolean;
}) {
  const { path, active, hasPanel, properties, bottomTab, setBottomTab, available } = opts;
  const panels = usePanelsContext();
  const search = useProjectSearch();
  const searchOpen = !!search?.open;
  const bottomOpen = searchOpen || (hasPanel && bottomTab !== null);
  const setReport = panels?.setReport;
  useEffect(() => {
    if (active) setReport?.({ path, bottomOpen, properties });
  }, [active, setReport, path, bottomOpen, properties]);

  // The tab shown last, opened again by Ctrl+J.
  const last = useRef<BottomTab>("problems");
  useEffect(() => {
    if (active && searchOpen) last.current = "search";
    else if (bottomTab) last.current = bottomTab;
  }, [active, searchOpen, bottomTab]);

  // Every file notes each request, so that a tab becoming active later does not act on an old one.
  const request = panels?.bottomRequest ?? null;
  const seen = useRef(request?.seq ?? 0);
  const state = useRef({ active, hasPanel, bottomOpen, available, search, setBottomTab });
  state.current = { active, hasPanel, bottomOpen, available, search, setBottomTab };
  useEffect(() => {
    if (!request || request.seq === seen.current) return;
    seen.current = request.seq;
    const s = state.current;
    if (!s.active) return;
    if (s.bottomOpen && request.op === "toggle") {
      s.search?.close();
      s.setBottomTab(null);
      return;
    }
    if (s.bottomOpen) return;
    const tab = last.current;
    if (tab === "search" || !s.hasPanel) s.search?.show();
    else s.setBottomTab(s.available(tab) ? tab : "problems");
  }, [request]);
}
