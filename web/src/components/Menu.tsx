import { useEffect, useLayoutEffect, useRef, type CSSProperties, type KeyboardEvent, type MouseEventHandler, type ReactNode } from "react";
import { CheckIcon } from "./Icons";
import { rememberOpener, useReturnFocus } from "./returnFocus";

const entries = '[role^="menuitem"]:not([disabled])';

/**
 * A menu (mockup E54): the look of all menus and their keys. The first entry has the focus,
 * ↑ ↓ go round, Home and End to the ends, Enter runs an entry (a button), Esc closes; then
 * the focus is back where it was.
 */
export function Menu(props: {
  label: string;
  onClose: () => void;
  /** Position and width; at least 220 px. */
  className: string;
  style?: CSSProperties;
  /** For the menus that close on a click beside them. */
  ref?: React.RefObject<HTMLDivElement | null>;
  onContextMenu?: MouseEventHandler;
  children: ReactNode;
}) {
  const opener = useReturnFocus();
  const own = useRef<HTMLDivElement>(null);
  const ref = props.ref ?? own;
  useEffect(() => {
    if (!ref.current) return;
    rememberOpener(ref.current, opener);
    ref.current.querySelector<HTMLElement>(entries)?.focus({ preventScroll: true });
  }, [ref, opener]);
  // Also after its content changed, e.g. the actions of "Insert step…".
  useLayoutEffect(() => {
    if (ref.current) keepInside(ref.current);
  });
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    // The link menu lies inside its link for React: the canvas must not take these keys as its own.
    if (e.key === "Escape" || e.key === "Enter" || e.key === " ") e.stopPropagation();
    if (e.key === "Escape") {
      e.preventDefault();
      return props.onClose();
    }
    if (e.target instanceof HTMLInputElement || e.ctrlKey || e.altKey || e.metaKey || e.shiftKey) return; // the search of "Insert step…"
    const all = [...e.currentTarget.querySelectorAll<HTMLElement>(entries)];
    const next = nextIndex(e.key, all.indexOf(document.activeElement as HTMLElement), all.length);
    if (next === null) return;
    e.preventDefault();
    e.stopPropagation();
    all[next]?.focus();
  };
  return (
    <div
      ref={ref}
      role="menu"
      aria-label={props.label}
      style={props.style}
      onKeyDown={onKeyDown}
      onContextMenu={props.onContextMenu}
      className={"rounded-lg border border-border bg-popover p-1 text-sm text-popover-foreground shadow-md " + props.className}
    >
      {props.children}
    </div>
  );
}

/** The space between a menu and the edge of the window or the canvas. */
const margin = 8;

/** How far a menu from start to end (px) moves to stay between min and max; its start wins if it is too long. */
export function shiftInside(start: number, end: number, min: number, max: number): number {
  return Math.max(Math.min(0, max - end), min - start);
}

/** Moves a menu that would be cut off at the edge of the window or of the canvas; a longer one scrolls. */
function keepInside(menu: HTMLElement) {
  menu.style.translate = "";
  menu.style.maxHeight = "";
  menu.style.overflowY = "";
  const clip = menu.closest("[data-menu-bounds]")?.getBoundingClientRect();
  const min = { x: Math.max(0, clip?.left ?? 0) + margin, y: Math.max(0, clip?.top ?? 0) + margin };
  const max = { x: Math.min(window.innerWidth, clip?.right ?? Infinity) - margin, y: Math.min(window.innerHeight, clip?.bottom ?? Infinity) - margin };
  let box = menu.getBoundingClientRect();
  if (box.width === 0 || max.y <= min.y) return;
  const zoom = box.width / menu.offsetWidth; // the link menu is drawn in the zoom of the canvas
  if (box.height > max.y - min.y) {
    menu.style.maxHeight = `${(max.y - min.y) / zoom}px`;
    menu.style.overflowY = "auto";
    box = menu.getBoundingClientRect();
  }
  const x = shiftInside(box.left, box.right, min.x, max.x) / zoom;
  const y = shiftInside(box.top, box.bottom, min.y, max.y) / zoom;
  if (x !== 0 || y !== 0) menu.style.translate = `${x}px ${y}px`;
}

/** The entry a key goes to from entry at (-1: none) of count, round the ends; null for other keys. */
export function nextIndex(key: string, at: number, count: number): number | null {
  if (count === 0) return null;
  switch (key) {
    case "ArrowDown":
      return (at + 1) % count;
    case "ArrowUp":
      return at <= 0 ? count - 1 : at - 1;
    case "Home":
      return 0;
    case "End":
      return count - 1;
    default:
      return null;
  }
}

/** The classes of an entry: a background always means "here" (pointer or focus). */
export const menuItemClass =
  "flex h-7.5 w-full cursor-pointer items-center gap-2.5 rounded-sm border-0 bg-transparent px-2 text-left text-sm whitespace-nowrap outline-none hover:bg-accent focus-visible:bg-accent disabled:cursor-default disabled:opacity-45 disabled:hover:bg-transparent";

/** The hint at the end of an entry: a shortcut, a number or a folder. */
const menuHintClass = "ml-auto font-mono text-2xs text-muted-foreground";

/** An entry with an icon (or its empty place) and a hint, e.g. the shortcut; with checked it is one of a choice (mockup E58). */
export function MenuItem(props: { label: string; icon?: ReactNode; checked?: boolean; hint?: string; danger?: boolean; disabled?: boolean; onClick?: () => void }) {
  return (
    // oxlint-disable-next-line runnel/raw-control -- the entry of all menus, its role depends on checked
    <button type="button" role={props.checked === undefined ? "menuitem" : "menuitemradio"} aria-checked={props.checked} disabled={props.disabled} onClick={props.onClick} className={menuItemClass + (props.danger ? " text-status-failed" : "")}>
      <span aria-hidden="true" className={"inline-flex w-3.75 shrink-0 justify-center [&_svg]:size-3.75" + (props.danger ? "" : " text-muted-foreground")}>
        {props.checked ? <CheckIcon /> : props.icon}
      </span>
      {props.label}
      {props.hint && <small className={menuHintClass}>{props.hint}</small>}
    </button>
  );
}

export const MenuLine = () => <hr className="mx-0 my-1 border-0 border-t border-border" />;
