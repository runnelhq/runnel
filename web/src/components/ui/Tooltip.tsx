import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { anchorOf, placeAt } from "./place";

/** The first tooltip comes after this time; the next ones at once while one was just shown. */
const delay = 500;
const warm = 300;

/** The attributes of an element with a tooltip: a short text and, if there is one, its shortcut. */
export const tip = (text: string | undefined, keys?: string) => ({ "data-tip": text || undefined, "data-tip-keys": keys });

/** For the rows of a list or tree: only with the pointer. On each move with the arrow keys it would cover the next row. */
export const rowTip = (text: string | undefined) => ({ ...tip(text), "data-tip-row": text ? "" : undefined, "aria-description": text || undefined });

const tipId = "runnel-tooltip";

/**
 * The tooltips of the whole page (mockup E55), mounted once: shown for the element with
 * data-tip (see tip) under the pointer after 0.5 s, at once on a move to the next one, and
 * on focus with the keyboard. A press, a key or scrolling hides it. For screen readers it is
 * the description of the element, unless its name says the same.
 */
export function Tooltips() {
  const [target, setTarget] = useState<HTMLElement | null>(null);
  const box = useRef<HTMLDivElement>(null);
  /** Where the pointer came onto the element. */
  const pointerY = useRef(0);

  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined;
    let shown: HTMLElement | null = null;
    let waiting: HTMLElement | null = null;
    let hiddenAt = -Infinity;
    const show = (el: HTMLElement | null) => {
      clearTimeout(timer);
      waiting = null;
      if (el === shown) return;
      if (shown) hiddenAt = performance.now();
      shown = el;
      setTarget(el);
    };
    const owner = (e: Event) => (e.target instanceof Element ? e.target.closest<HTMLElement>("[data-tip]") : null);
    const over = (e: PointerEvent) => {
      if (e.pointerType === "touch") return;
      const el = owner(e);
      if (el === shown || (el && el === waiting)) return;
      const next = shown !== null || performance.now() - hiddenAt < warm;
      show(null);
      if (!el || e.buttons) return;
      pointerY.current = e.clientY;
      if (next) return show(el);
      waiting = el;
      timer = setTimeout(() => el.isConnected && show(el), delay);
    };
    const focus = (e: FocusEvent) => {
      const el = owner(e);
      show(el?.matches(":focus-visible:not([data-tip-row])") ? el : null);
    };
    const hide = () => {
      show(null);
      hiddenAt = -Infinity;
    };
    const leave = (e: PointerEvent) => !e.relatedTarget && hide();
    document.addEventListener("pointerover", over);
    document.addEventListener("pointerout", leave);
    document.addEventListener("focusin", focus);
    document.addEventListener("focusout", hide);
    for (const type of ["pointerdown", "keydown", "scroll", "wheel"]) document.addEventListener(type, hide, { capture: true, passive: true });
    window.addEventListener("blur", hide);
    return () => {
      clearTimeout(timer);
      document.removeEventListener("pointerover", over);
      document.removeEventListener("pointerout", leave);
      document.removeEventListener("focusin", focus);
      document.removeEventListener("focusout", hide);
      for (const type of ["pointerdown", "keydown", "scroll", "wheel"]) document.removeEventListener(type, hide, { capture: true });
      window.removeEventListener("blur", hide);
    };
  }, []);

  const text = target?.dataset.tip;
  const keys = target?.dataset.tipKeys;
  useLayoutEffect(() => {
    const el = box.current;
    if (!el || !target || !text) return;
    el.showPopover();
    const at = placeAt(anchorOf(target.getBoundingClientRect(), pointerY.current), { width: el.offsetWidth, height: el.offsetHeight }, { width: window.innerWidth, height: window.innerHeight }, 6, "center");
    el.style.left = `${at.left}px`;
    el.style.top = `${at.top}px`;
    if (target.getAttribute("aria-label") === text || target.hasAttribute("aria-describedby")) return;
    target.setAttribute("aria-describedby", tipId);
    return () => target.removeAttribute("aria-describedby");
  }, [target, text, keys]);

  if (!target || !text) return null;
  return (
    <div
      ref={box}
      id={tipId}
      role="tooltip"
      popover="manual"
      className="pointer-events-none fixed inset-auto m-0 max-w-80 rounded-sm border-0 bg-foreground px-2 py-1 text-2xs break-words whitespace-pre-line text-background shadow-md"
    >
      {text}
      {keys && <kbd className="ml-2 rounded-sm border border-current px-1.25 font-mono text-2xs">{keys}</kbd>}
    </div>
  );
}
