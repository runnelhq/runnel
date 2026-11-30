import { createContext, useContext, useState } from "react";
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
export function useLayoutWidths(): { sidebar: Width; properties: Width; setPropertiesOpen: (open: boolean) => void } {
  const win = useWindowSize().width;
  const [propertiesOpen, setPropertiesOpen] = useState(false);
  const [side, setSide] = useStoredSize("runnel.layout.sidebarWidth");
  const [props, setProps] = useStoredSize("runnel.layout.propertiesWidth");
  const room = win - minCanvas;
  const sideMax = Math.max(sidebarWidth.min, Math.min(sidebarWidth.max, room - (propertiesOpen ? propertiesWidth.min : 0)));
  const sideValue = Math.min(clamp(side ?? sidebarWidth.default, sidebarWidth.min, sidebarWidth.max), sideMax);
  const propsMax = Math.max(propertiesWidth.min, Math.min(Math.round(win / 2), room - sideValue));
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
