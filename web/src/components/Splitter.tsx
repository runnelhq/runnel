import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type CSSProperties,
  type KeyboardEvent,
  type PointerEvent,
  type ReactNode,
  type RefObject,
} from "react";
import { tip } from "./ui/Tooltip";

function readSize(key: string | null): number | null {
  if (!key) return null;
  try {
    const v = Number(localStorage.getItem(key));
    return Number.isFinite(v) && v > 0 ? v : null;
  } catch {
    return null;
  }
}

/**
 * A size in pixels remembered in the browser under key (mockup E27); null: the default.
 * The key may change (the bottom panel has one per tab); the value then follows it.
 */
export function useStoredSize(key: string | null): [number | null, (v: number | null) => void] {
  const [state, setState] = useState(() => ({ key, value: readSize(key) }));
  let value = state.value;
  if (state.key !== key) {
    value = readSize(key);
    setState({ key, value });
  }
  const set = useCallback(
    (v: number | null) => {
      setState({ key, value: v });
      if (!key) return;
      try {
        if (v === null) localStorage.removeItem(key);
        else localStorage.setItem(key, String(Math.round(v)));
      } catch {
        // storage not available: the size applies until the page is reloaded
      }
    },
    [key],
  );
  return [value, set];
}

/** Height of the explorer in pixels, remembered in the browser; null: the default split. */
export function useExplorerHeight(): [number | null, (h: number | null) => void] {
  return useStoredSize("runnel.layout.explorerHeight");
}

/** The size of an element (or of its parent), followed while it changes. */
export function useObservedSize(ref: RefObject<HTMLElement | null>, parent = false): { width: number; height: number } {
  const [size, setSize] = useState({ width: 0, height: 0 });
  useEffect(() => {
    const el = parent ? ref.current?.parentElement : ref.current;
    if (!el) return;
    const update = () => setSize((s) => (s.width === el.clientWidth && s.height === el.clientHeight ? s : { width: el.clientWidth, height: el.clientHeight }));
    update();
    const observer = new ResizeObserver(update);
    observer.observe(el);
    return () => observer.disconnect();
  }, [ref, parent]);
  return size;
}

/** The size of the window, followed while it changes. */
export function useWindowSize(): { width: number; height: number } {
  const [size, setSize] = useState(() => ({ width: window.innerWidth, height: window.innerHeight }));
  useEffect(() => {
    const update = () => setSize({ width: window.innerWidth, height: window.innerHeight });
    window.addEventListener("resize", update);
    return () => window.removeEventListener("resize", update);
  }, []);
  return size;
}

/**
 * A line between two panels that changes the size of one of them (mockup E27): dragging it,
 * the arrow keys while it has the focus (16 px, with Shift 64 px), Home and End for the limits;
 * a double-click returns to the default (null). The band is invisible until hovered.
 */
export function ResizeHandle(props: {
  label: string;
  /** "vertical": a line between columns that changes a width; "horizontal": between rows. */
  orientation: "vertical" | "horizontal";
  value: number;
  min: number;
  max: number;
  /** -1: the size grows when the line moves left or up (properties, bottom panel). */
  sign?: 1 | -1;
  onSize: (v: number | null) => void;
  /** Where the band sits in its positioned parent. */
  className: string;
  style?: CSSProperties;
}) {
  const { onSize } = props;
  const vertical = props.orientation === "vertical";
  const sign = props.sign ?? 1;
  const [dragging, setDragging] = useState(false);
  // The limits can change while dragging (another panel gives way); the latest ones apply.
  const limits = useRef({ min: props.min, max: props.max });
  limits.current = { min: props.min, max: props.max };
  const clamp = (v: number) => Math.round(Math.max(limits.current.min, Math.min(v, limits.current.max)));

  const onPointerDown = (e: PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return;
    e.preventDefault();
    const pos = (ev: { clientX: number; clientY: number }) => (vertical ? ev.clientX : ev.clientY);
    const from = pos(e);
    const start = props.value;
    e.currentTarget.setPointerCapture(e.pointerId);
    setDragging(true);
    // The resize cursor applies on the whole page while dragging, and no text is selected.
    const body = document.body.style;
    const before = { cursor: body.cursor, userSelect: body.userSelect };
    body.cursor = vertical ? "col-resize" : "row-resize";
    body.userSelect = "none";
    const move = (ev: globalThis.PointerEvent) => onSize(clamp(start + sign * (pos(ev) - from)));
    const up = () => {
      setDragging(false);
      body.cursor = before.cursor;
      body.userSelect = before.userSelect;
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      window.removeEventListener("pointercancel", up);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
    // A cancelled pointer (touch taken over by the browser, pen out of range) ends the drag too.
    window.addEventListener("pointercancel", up);
  };
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const step = e.shiftKey ? 64 : 16;
    const [less, more] = vertical ? ["ArrowLeft", "ArrowRight"] : ["ArrowUp", "ArrowDown"];
    if (e.key === less || e.key === more) {
      e.preventDefault();
      onSize(clamp(props.value + sign * (e.key === more ? step : -step)));
    } else if (e.key === "Home" || e.key === "End") {
      e.preventDefault();
      onSize(clamp(e.key === "Home" ? limits.current.min : limits.current.max));
    }
  };

  return (
    <div
      role="separator"
      aria-orientation={props.orientation}
      aria-label={props.label}
      aria-valuenow={Math.round(props.value)}
      aria-valuemin={Math.round(props.min)}
      aria-valuemax={Math.round(Math.max(props.min, props.max))}
      tabIndex={0}
      {...tip("Drag to resize · double-click: default")}
      onPointerDown={onPointerDown}
      onDoubleClick={() => onSize(null)}
      onKeyDown={onKeyDown}
      style={props.style}
      className={
        `absolute z-20 outline-none hover:bg-ring/40 focus-visible:bg-ring/60 ${vertical ? "cursor-col-resize" : "cursor-row-resize"} ${props.className}` +
        (dragging ? " bg-ring/60" : "")
      }
    />
  );
}

/** Smallest heights of the explorer and of the palette below it. */
export const minExplorer = 120;
export const minPalette = 160;

/**
 * The line between explorer and palette: dragging it (or ↑/↓ while it has the focus)
 * changes the height of the explorer, a double-click returns to the default split.
 */
export function Splitter(props: {
  /** The sidebar holding explorer and palette, for the limits. */
  container: RefObject<HTMLElement | null>;
  /** The explorer, for its current height. */
  explorer: RefObject<HTMLElement | null>;
  height: number | null;
  onHeight: (h: number | null) => void;
}) {
  const total = useObservedSize(props.container).height;
  const shown = useObservedSize(props.explorer).height;
  return (
    <div className="relative h-0 shrink-0">
      <ResizeHandle
        label="Resize explorer and palette"
        orientation="horizontal"
        value={props.height ?? (shown || minExplorer)}
        min={minExplorer}
        max={Math.max(minExplorer, total - minPalette)}
        onSize={props.onHeight}
        className="inset-x-0 -top-0.75 h-1.5"
      />
    </div>
  );
}

/** Smallest width of each side of a split into input and output (mockup E27). */
export const minSplitSide = 240;

/**
 * Two columns side by side, e.g. input and output in the tab "Data" and in "Try it"
 * (mockup E27): the line between them is a ResizeHandle for the width of the left column.
 */
export function ColumnSplit(props: { storageKey: string; defaultWidth: number; className: string; children: [ReactNode, ReactNode] }) {
  const ref = useRef<HTMLDivElement>(null);
  const room = useObservedSize(ref).width;
  const [stored, setStored] = useStoredSize(props.storageKey);
  const max = Math.max(minSplitSide, room - minSplitSide);
  const wanted = Math.max(minSplitSide, stored ?? props.defaultWidth);
  const width = room > 0 ? Math.min(wanted, max) : wanted;
  return (
    <div ref={ref} className={"relative grid " + props.className} style={{ gridTemplateColumns: `${width}px 1fr` }}>
      {props.children}
      <ResizeHandle
        label="Resize input and output"
        orientation="vertical"
        value={width}
        min={minSplitSide}
        max={max}
        onSize={setStored}
        className="inset-y-0 w-1.5"
        style={{ left: width - 3 }}
      />
    </div>
  );
}
