import { createContext, useCallback, useContext, useRef, useState } from "react";
import { useStoredSize, useWindowSize } from "./components/Splitter";

/** Widths of the sidebar and the properties panel (mockup E27): defaults and limits in pixels. */
export const sidebarWidth = { default: 280, min: 200, max: 480 };
export const propertiesWidth = { default: 320, min: 280 };
/** The canvas keeps at least this width while the window is large enough. */
export const minCanvas = 360;

/** A width as shown, its limits now, and how to change it (null: the default). */
export type Width = { value: number; min: number; max: number; set: (v: number | null) => void };

/**
 * The widths of sidebar and properties for the current window. The wanted widths are
 * remembered in the browser; when the window is too small for them, the properties give way
 * first, then the sidebar, so that the canvas keeps its width. The remembered widths apply
 * again when the window grows.
 */
export function useLayoutWidths(sidebarShown = true): { sidebar: Width; properties: Width; setPropertiesOpen: (open: boolean) => void } {
  const win = useWindowSize().width;
  const [propertiesOpen, setPropertiesOpen] = useState(false);
  const [side, setSide] = useStoredSize("runnel.layout.sidebarWidth");
  const [props, setProps] = useStoredSize("runnel.layout.propertiesWidth");
  const room = win - minCanvas;
  const sideMax = Math.max(sidebarWidth.min, Math.min(sidebarWidth.max, room - (propertiesOpen ? propertiesWidth.min : 0)));
  const sideValue = Math.min(clamp(side ?? sidebarWidth.default, sidebarWidth.min, sidebarWidth.max), sideMax);
  // A hidden sidebar (mockup E30) leaves its width to canvas and properties.
  const propsMax = Math.max(propertiesWidth.min, Math.min(Math.round(win / 2), room - (sidebarShown ? sideValue : 0)));
  const propsValue = clamp(props ?? propertiesWidth.default, propertiesWidth.min, propsMax);
  return {
    sidebar: { value: sideValue, min: sidebarWidth.min, max: sideMax, set: setSide },
    properties: { value: propsValue, min: propertiesWidth.min, max: propsMax, set: setProps },
    setPropertiesOpen,
  };
}

function clamp(v: number, min: number, max: number): number {
  return Math.max(min, Math.min(v, max));
}

/** The width of the properties panel for the panel itself; it says whether it is shown. */
export const PropertiesWidth = createContext<{ width: Width; onOpen: (open: boolean) => void }>({
  width: { value: propertiesWidth.default, min: propertiesWidth.min, max: propertiesWidth.default, set: () => {} },
  onOpen: () => {},
});

export function usePropertiesWidth() {
  return useContext(PropertiesWidth);
}

// ---------- Hide panels and maximize the canvas (mockup E30) ----------

const sidebarKey = "runnel.layout.sidebarHidden";
const propertiesKey = "runnel.layout.propertiesHidden";

/** Hidden or shown, remembered per browser (not per project); without storage until the page is loaded again. */
function useHidden(key: string): [boolean, (hidden: boolean) => void] {
  const [hidden, setHidden] = useState(() => {
    try {
      return localStorage.getItem(key) === "1";
    } catch {
      return false;
    }
  });
  const set = useCallback(
    (h: boolean) => {
      setHidden(h);
      try {
        if (h) localStorage.setItem(key, "1");
        else localStorage.removeItem(key);
      } catch {
        // not remembered
      }
    },
    [key],
  );
  return [hidden, set];
}

/** What the file shown now reports about its panels, for the switches in the header. */
export interface PanelReport {
  path: string;
  /** The panel below is open (a tab or the search). */
  bottomOpen: boolean;
  /** The properties belong to what is shown (the canvas of a workflow or pipeline). */
  properties: boolean;
}

/** A request to the shown file for its panel below: Ctrl+J and the switch. */
export interface BottomRequest {
  op: "toggle" | "open";
  seq: number;
}

/** Shown and hidden panels: sidebar, properties, the panel below and the maximized canvas. */
export interface Panels {
  /** Shown now (not hidden and not maximized). */
  sidebar: boolean;
  properties: boolean;
  maximized: boolean;
  bottomRequest: BottomRequest | null;
  report: PanelReport | null;
  setReport: (r: PanelReport) => void;
  toggleSidebar: () => void;
  showSidebar: () => void;
  toggleProperties: () => void;
  /** Explicit jumps (a problem, an expression, a step from the log) show the properties. */
  showProperties: () => void;
  hideProperties: () => void;
  toggleBottom: () => void;
  /** A tab of the panel below chosen while maximized ends maximizing. */
  bottomShown: () => void;
  toggleMaximize: () => void;
}

export function usePanels(): Panels {
  const [sidebarHidden, setSidebarHidden] = useHidden(sidebarKey);
  const [propertiesHidden, setPropertiesHidden] = useHidden(propertiesKey);
  const [maximized, setMaximized] = useState(false);
  const [bottomRequest, setBottomRequest] = useState<BottomRequest | null>(null);
  const [report, setReport] = useState<PanelReport | null>(null);
  const max = useRef(maximized);
  max.current = maximized;
  // Showing one panel while maximized ends maximizing; the others stay hidden.
  const endMaximized = useCallback(
    (keep: "sidebar" | "properties" | "bottom") => {
      if (!max.current) return;
      setMaximized(false);
      if (keep !== "sidebar") setSidebarHidden(true);
      if (keep !== "properties") setPropertiesHidden(true);
    },
    [setSidebarHidden, setPropertiesHidden],
  );
  const hidden = useRef({ sidebar: sidebarHidden, properties: propertiesHidden });
  hidden.current = { sidebar: sidebarHidden, properties: propertiesHidden };
  const request = useCallback((op: BottomRequest["op"]) => setBottomRequest((r) => ({ op, seq: (r?.seq ?? 0) + 1 })), []);
  // The actions keep their identity: effects and handlers that use them do not run again.
  const toggleSidebar = useCallback(() => {
    if (max.current) return endMaximized("sidebar");
    setSidebarHidden(!hidden.current.sidebar);
  }, [endMaximized, setSidebarHidden]);
  const showSidebar = useCallback(() => {
    if (max.current) return endMaximized("sidebar");
    setSidebarHidden(false);
  }, [endMaximized, setSidebarHidden]);
  const toggleProperties = useCallback(() => {
    if (max.current) return endMaximized("properties");
    setPropertiesHidden(!hidden.current.properties);
  }, [endMaximized, setPropertiesHidden]);
  const showProperties = useCallback(() => {
    if (max.current) return endMaximized("properties");
    setPropertiesHidden(false);
  }, [endMaximized, setPropertiesHidden]);
  const hideProperties = useCallback(() => setPropertiesHidden(true), [setPropertiesHidden]);
  const toggleBottom = useCallback(() => {
    if (max.current) {
      endMaximized("bottom");
      return request("open");
    }
    request("toggle");
  }, [endMaximized, request]);
  const bottomShown = useCallback(() => endMaximized("bottom"), [endMaximized]);
  const toggleMaximize = useCallback(() => setMaximized((m) => !m), []);
  const setReportOf = useCallback(
    (r: PanelReport) => setReport((cur) => (cur && cur.path === r.path && cur.bottomOpen === r.bottomOpen && cur.properties === r.properties ? cur : r)),
    [],
  );
  return {
    sidebar: !sidebarHidden && !maximized,
    properties: !propertiesHidden && !maximized,
    maximized,
    bottomRequest,
    report,
    setReport: setReportOf,
    toggleSidebar,
    showSidebar,
    toggleProperties,
    showProperties,
    hideProperties,
    toggleBottom,
    bottomShown,
    toggleMaximize,
  };
}

export const PanelsContext = createContext<Panels | null>(null);
export const usePanelsContext = () => useContext(PanelsContext);
