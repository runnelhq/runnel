import { useEffect, useRef, useState } from "react";
import { kindOf, tabName } from "../files";
import { BackIcon, ChevronIcon, KindIcon } from "./Icons";

/**
 * Moving a tab with the mouse (mockup E35, design/mockups/e35-tabs.html): only within the tab
 * bar, starting after 4 px, without selecting the tab. The tab stays dimmed in its place, a
 * ghost follows the mouse and a marker shows where it lands; near an edge with hidden tabs the
 * bar scrolls by itself. Esc cancels; outside the bar there is no marker and dropping changes nothing.
 */

/**
 * A tab being dragged: the gap it would land in (slot 0 is before the first tab; null: outside
 * the bar) and the x of the marker in the container of the bar.
 */
export type TabDragState = { path: string; x: number; y: number; slot: number | null; marker: number; edge: "left" | "right" | null };

/** Width of the zones at the edges that scroll the bar while dragging. */
export const edgeZone = 24;
const threshold = 4;

export function useTabDrag(opts: {
  bar: React.RefObject<HTMLDivElement | null>;
  paths: string[];
  /** Moves the tab to index (its new place). */
  onDrop: (path: string, index: number) => void;
  onDragging?: (dragging: boolean) => void;
}) {
  const [drag, setDrag] = useState<TabDragState | null>(null);
  const latest = useRef(opts);
  latest.current = opts;
  // A click right after a drag (or a cancelled one) does not select the tab.
  const dragged = useRef(false);
  const stop = useRef<(() => void) | null>(null);
  useEffect(() => () => stop.current?.(), []);

  const start = (path: string, e: React.PointerEvent) => {
    dragged.current = false;
    if (e.button !== 0 || (e.target as Element).closest("button")) return;
    const x0 = e.clientX;
    const y0 = e.clientY;
    let started = false;
    let current: TabDragState | null = null;
    let frame = 0;
    const update = (x: number, y: number) => {
      const el = latest.current.bar.current;
      if (!el) return;
      current = { path, x, y, ...placeIn(el, x, y) };
      setDrag(current);
    };
    // In a zone at the edge the bar scrolls by itself, faster near the edge.
    const tick = () => {
      const el = latest.current.bar.current;
      if (current?.edge && el) {
        const r = el.getBoundingClientRect();
        const dist = current.edge === "left" ? current.x - r.left : r.right - current.x;
        const speed = 4 + Math.round((8 * (edgeZone - Math.max(0, Math.min(dist, edgeZone)))) / edgeZone);
        el.scrollLeft += current.edge === "left" ? -speed : speed;
        update(current.x, current.y);
      }
      frame = requestAnimationFrame(tick);
    };
    const onMove = (ev: PointerEvent) => {
      if (!started) {
        if (Math.hypot(ev.clientX - x0, ev.clientY - y0) < threshold) return;
        started = true;
        dragged.current = true;
        document.body.style.userSelect = "none";
        latest.current.onDragging?.(true);
        frame = requestAnimationFrame(tick);
      }
      update(ev.clientX, ev.clientY);
    };
    const end = (drop: boolean) => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      window.removeEventListener("pointercancel", onCancel);
      window.removeEventListener("keydown", onKey, true);
      stop.current = null;
      if (!started) return;
      cancelAnimationFrame(frame);
      document.body.style.userSelect = "";
      latest.current.onDragging?.(false);
      setDrag(null);
      const slot = current?.slot;
      if (!drop || slot == null) return;
      const from = latest.current.paths.indexOf(path);
      const to = slot > from ? slot - 1 : slot;
      if (from >= 0 && to !== from) latest.current.onDrop(path, to);
    };
    const onUp = () => end(true);
    const onCancel = () => end(false);
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key !== "Escape" || !started) return;
      ev.preventDefault();
      ev.stopPropagation();
      end(false);
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
    window.addEventListener("pointercancel", onCancel);
    window.addEventListener("keydown", onKey, true);
    stop.current = onCancel;
  };

  return { drag, start, wasDragged: () => dragged.current };
}

/** Where the mouse is over the bar: the gap between two tabs, its x in the bar and the edge zone. */
function placeIn(el: HTMLElement, x: number, y: number): Pick<TabDragState, "slot" | "marker" | "edge"> {
  const r = el.getBoundingClientRect();
  if (x < r.left || x > r.right || y < r.top || y > r.bottom) return { slot: null, marker: 0, edge: null };
  const tabs = [...el.querySelectorAll<HTMLElement>('[role="tab"]')];
  const i = tabs.findIndex((t) => {
    const b = t.getBoundingClientRect();
    return x < b.left + b.width / 2;
  });
  const slot = i < 0 ? tabs.length : i;
  // The marker is placed in the bar's container (the bar itself scrolls), at the left edge of
  // the tab after the gap or at the end of the last tab.
  const last = tabs[tabs.length - 1]?.getBoundingClientRect();
  const at = slot < tabs.length ? tabs[slot].getBoundingClientRect().left : (last?.right ?? r.left);
  const marker = at - (el.parentElement?.getBoundingClientRect().left ?? r.left);
  const edge =
    x < r.left + edgeZone && el.scrollLeft > 1
      ? "left"
      : x > r.right - edgeZone && el.scrollLeft + el.clientWidth < el.scrollWidth - 1
        ? "right"
        : null;
  return { slot, marker, edge };
}

/** The marker where the tab lands: 2 px in the ring colour with short caps. */
export function DropMarker(props: { left: number }) {
  const cap = "absolute -left-0.75 h-0.5 w-2 rounded-[1px] bg-ring";
  return (
    <div
      aria-hidden="true"
      data-testid="tab-drop-marker"
      className="pointer-events-none absolute top-0.75 bottom-0.75 z-3 -ml-px w-0.5 rounded-[1px] bg-ring"
      style={{ left: props.left }}
    >
      <span className={cap + " top-0"} />
      <span className={cap + " bottom-0"} />
    </div>
  );
}

/** The ghost under the mouse: symbol, name and the place the tab would get. */
export function DragGhost(props: { drag: TabDragState; paths: string[] }) {
  const { drag, paths } = props;
  const from = paths.indexOf(drag.path);
  const position = drag.slot === null ? null : (drag.slot > from ? drag.slot - 1 : drag.slot) + 1;
  return (
    <div
      aria-hidden="true"
      data-testid="tab-drag-ghost"
      style={{ left: drag.x + 14, top: drag.y + 10 }}
      className="pointer-events-none fixed z-50 inline-flex h-6.5 items-center gap-1.5 rounded-md border border-border bg-card px-2.5 text-sm whitespace-nowrap text-card-foreground opacity-92 shadow-md"
    >
      <KindIcon kind={kindOf(drag.path)} width={14} height={14} className="text-muted-foreground" />
      {tabName(drag.path)}
      {position !== null && (
        <small className="text-2xs text-muted-foreground">
          → position {position} of {paths.length}
        </small>
      )}
    </div>
  );
}

/** A zone at an edge with hidden tabs, only while dragging; it lights up while it scrolls. */
export function EdgeZone(props: { side: "left" | "right"; right?: number; on: boolean }) {
  return (
    <div
      aria-hidden="true"
      data-testid={`tabs-edge-${props.side}`}
      className={
        "pointer-events-none absolute top-0 bottom-px z-4 grid place-items-center " +
        (props.side === "left" ? "left-0 border-r " : "border-l ") +
        (props.on ? "border-ring/50 bg-ring/20 text-ring" : "border-border bg-muted/90 text-muted-foreground")
      }
      style={{ width: edgeZone, right: props.side === "right" ? props.right : undefined }}
    >
      {props.side === "left" ? <BackIcon width={14} height={14} /> : <ChevronIcon open={false} width={14} height={14} />}
    </div>
  );
}
