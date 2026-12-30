import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { keyHint, matches } from "../shortcuts";
import { kindOf, tabName } from "../files";
import type { MappingOrigin } from "../mapping";
import { ChevronIcon, CloseIcon, KindIcon } from "./Icons";
import { OpenFilesList, TabMenu } from "./OpenFiles";
import { DragGhost, DropMarker, EdgeZone, useTabDrag } from "./TabDrag";
import { IconButton } from "./ui/Button";
import { rowTip, tip } from "./ui/Tooltip";

/**
 * Tabs of the open files; the active tab has a line in the primary colour on top. With many
 * tabs they first get narrower (long names end in "…"), then the bar scrolls without a
 * visible scrollbar: the mouse wheel scrolls it sideways, the active tab is kept in view and
 * a fade at the edge shows that more tabs are there. Tabs stay at least 160 px wide so that
 * their names can be read (mockup E21). "▾ n" at the end lists all open files (Ctrl+Shift+L),
 * a right click on a tab opens its menu. A tab can be moved by dragging it within the bar, with
 * Alt+Shift+← / → (the active tab) and from its menu (mockup E35).
 */
export function Tabs(props: {
  paths: string[];
  active: string | null;
  /** Pipelines opened from a mapping: "↳ <id>" after the name (mockup S56b, state open). */
  origins?: Record<string, MappingOrigin>;
  /** Paths with unsaved changes: ● instead of ×, × on hover (mockup E6a). */
  dirty?: Set<string>;
  onSelect: (path: string) => void;
  onClose: (path: string) => void;
  /** A double-click on a tab maximizes the canvas or restores the panels (mockup E30). */
  onMaximize?: () => void;
  /** Closes several files; those with unsaved changes ask one after the other. */
  onCloseMany: (paths: string[]) => void;
  /** Missing until the folder of the project is known. */
  onCopyPath?: (path: string) => void;
  onReveal: (path: string) => void;
  /** Moves a tab to index (its new place). */
  onMove: (path: string, index: number) => void;
  /** A tab is being dragged: the status bar shows how to drop or cancel. */
  onDragging?: (dragging: boolean) => void;
}) {
  const bar = useRef<HTMLDivElement>(null);
  const allButton = useRef<HTMLButtonElement>(null);
  const [more, setMore] = useState({ left: false, right: false });
  const [list, setList] = useState(false);
  const [menu, setMenu] = useState<{ path: string; x: number; y: number } | null>(null);
  const dirty = props.dirty ?? noDirty;
  // Screen readers hear where a moved tab went.
  const [moved, setMoved] = useState("");
  const latest = useRef(props);
  latest.current = props;
  const move = useRef((path: string, index: number) => {
    const { paths, onMove } = latest.current;
    if (index < 0 || index >= paths.length || paths[index] === path) return;
    onMove(path, index);
    setMoved(`Moved ${tabName(path)} to position ${index + 1} of ${paths.length}`);
  }).current;
  const { drag, start, wasDragged } = useTabDrag({ bar, paths: props.paths, onDrop: move, onDragging: props.onDragging });

  // Alt+Shift+← / → move the active tab, but not inside a text editor: there CodeMirror
  // keeps the keys for selecting by syntax.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!matches(e, "moveTab")) return;
      if (e.target instanceof Element && e.target.closest(".cm-editor")) return;
      const { paths, active } = latest.current;
      if (!active) return;
      e.preventDefault();
      e.stopPropagation();
      move(active, paths.indexOf(active) + (e.key === "ArrowLeft" ? -1 : 1));
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [move]);

  // Ctrl+Shift+L opens the list of the open files (Ctrl+Shift+E is the larger expression editor, S35b).
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (matches(e, "openFiles")) {
        e.preventDefault();
        setList((l) => !l);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  // Which edges hide tabs: after scrolling, resizing and when tabs come or go.
  const measure = () => {
    const el = bar.current;
    if (!el) return;
    const left = el.scrollLeft > 1;
    const right = el.scrollLeft + el.clientWidth < el.scrollWidth - 1;
    setMore((m) => (m.left === left && m.right === right ? m : { left, right }));
  };
  useLayoutEffect(measure, [props.paths]);
  useEffect(() => {
    const el = bar.current;
    if (!el) return;
    const observer = new ResizeObserver(measure);
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  // The active tab is always in view, e.g. when a file opens at the end of a long bar.
  useEffect(() => {
    const tab = bar.current?.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]');
    tab?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
  }, [props.active, props.paths]);

  return (
    <div className="relative flex h-9 min-w-0 shrink-0 bg-muted shadow-[inset_0_-1px_0_var(--border)]">
      {/* The line below the tabs is an inset shadow that the active tab covers: a tab reaching
          over a border would make the bar scroll vertically (overflow-x: auto implies y). */}
      <div
        ref={bar}
        role="tablist"
        aria-label="Open files"
        onScroll={measure}
        onWheel={(e) => {
          // An ordinary mouse wheel only scrolls vertically: turn it into scrolling sideways.
          if (bar.current && Math.abs(e.deltaY) > Math.abs(e.deltaX)) bar.current.scrollLeft += e.deltaY;
        }}
        className="no-scrollbar flex min-w-0 flex-1 overflow-x-auto overflow-y-hidden"
      >
        {props.paths.map((path) => {
          const active = path === props.active;
          const dirty = props.dirty?.has(path) ?? false;
          const name = tabName(path);
          const origin = props.origins?.[path];
          return (
            <div
              key={path}
              role="tab"
              aria-selected={active}
              {...rowTip(`${path.startsWith(":") ? name : path}${origin ? ` · opened from mapping ${origin.action} of ${tabName(origin.path)}` : ""}${dirty ? " – unsaved changes" : ""} · double-click: maximize`)}
              data-dirty={dirty || undefined}
              tabIndex={0}
              onPointerDown={(e) => start(path, e)}
              onClick={() => !wasDragged() && props.onSelect(path)}
              onDoubleClick={(e) => !(e.target as Element).closest("button") && props.onMaximize?.()}
              onAuxClick={(e) => e.button === 1 && props.onClose(path)}
              onContextMenu={(e) => {
                e.preventDefault();
                setMenu({ path, x: e.clientX, y: e.clientY });
              }}
              onKeyDown={(e) => e.key === "Enter" && props.onSelect(path)}
              className={
                (origin ? "max-w-72 " : "max-w-60 ") +
                "flex min-w-40 shrink cursor-default items-center gap-2 border-r border-border pr-3 pl-4 select-none " +
                (drag?.path === path ? "opacity-45 " : "") +
                (active ? "bg-background text-foreground shadow-[inset_0_2px_0_var(--primary)]" : "text-muted-foreground")
              }
            >
              <KindIcon kind={kindOf(path)} className="shrink-0" />
              <span className="min-w-0 flex-1 truncate">{name}</span>
              {origin && <span className="max-w-24 shrink-0 truncate text-xs text-muted-foreground">↳ {origin.action}</span>}
              <IconButton
                size={20}
                onMuted
                label={`Close ${name}`}
                tooltip="Close"
                onClick={(e) => {
                  e.stopPropagation();
                  props.onClose(path);
                }}
                className="group"
              >
                {dirty ? (
                  <>
                    <span className="text-2xs text-foreground group-hover:hidden">●</span>
                    <CloseIcon width={12} height={12} className="hidden group-hover:block" />
                  </>
                ) : (
                  <CloseIcon width={12} height={12} />
                )}
              </IconButton>
            </div>
          );
        })}
      </div>
      {drag && drag.slot !== null && <DropMarker left={drag.marker} />}
      {more.left && <Fade side="left" />}
      {more.right && <Fade side="right" right={allButtonWidth} />}
      {drag && more.left && <EdgeZone side="left" on={drag.edge === "left"} />}
      {drag && more.right && <EdgeZone side="right" right={allButtonWidth} on={drag.edge === "right"} />}
      {drag && <DragGhost drag={drag} paths={props.paths} />}
      <div aria-live="polite" data-testid="tab-moved" className="sr-only">
        {moved}
      </div>
      {/* oxlint-disable-next-line runnel/raw-control -- part of the row of tabs */}
      <button
        ref={allButton}
        type="button"
        aria-label={`All open files (${props.paths.length})`}
        aria-expanded={list}
        {...tip("All open files", keyHint("openFiles"))}
        onClick={() => setList((l) => !l)}
        className={
          "flex shrink-0 cursor-pointer items-center gap-1 border-0 border-l border-border px-2.5 text-xs " +
          (list ? "bg-background text-foreground" : "bg-muted text-muted-foreground hover:text-foreground")
        }
        style={{ width: allButtonWidth }}
      >
        <ChevronIcon open width={14} height={14} />
        <b className="font-semibold">{props.paths.length}</b>
      </button>
      {list && (
        <OpenFilesList
          paths={props.paths}
          active={props.active}
          dirty={dirty}
          button={allButton}
          onSelect={props.onSelect}
          onClose={props.onClose}
          onCloseMany={(paths) => {
            setList(false);
            props.onCloseMany(paths);
          }}
          onDismiss={() => setList(false)}
        />
      )}
      {menu && (
        <TabMenu
          {...menu}
          paths={props.paths}
          dirty={dirty}
          onCloseMany={props.onCloseMany}
          onCopyPath={props.onCopyPath}
          onReveal={props.onReveal}
          onMove={move}
          onDismiss={() => setMenu(null)}
        />
      )}
    </div>
  );
}

const noDirty = new Set<string>();
/** Width of "▾ n" at the end of the bar; the right fade ends before it. */
const allButtonWidth = 56;

/** A fade at the edge of the bar where more tabs are hidden. */
function Fade(props: { side: "left" | "right"; right?: number }) {
  return (
    <div
      aria-hidden="true"
      data-testid={`tabs-more-${props.side}`}
      className={"pointer-events-none absolute top-0 bottom-px w-8 " + (props.side === "left" ? "left-0" : "")}
      style={{ right: props.side === "right" ? (props.right ?? 0) : undefined, background: `linear-gradient(to ${props.side === "left" ? "right" : "left"}, var(--muted), transparent)` }}
    />
  );
}
