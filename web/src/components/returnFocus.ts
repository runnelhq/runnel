import { useEffect, useState } from "react";

/** What had the focus when a menu opened: a dialog opened from an entry gives the focus back there. */
const openers = new WeakMap<Element, Element | null>();

export const rememberOpener = (menu: Element, opener: Element | null) => void openers.set(menu, opener);

const focused = () => {
  const now = document.activeElement;
  const menu = now?.closest('[role="menu"]');
  return menu && openers.has(menu) ? (openers.get(menu) ?? null) : now;
};

/**
 * Gives the focus back to the element that had it when a dialog or menu opened, once it is
 * closed (WAI-ARIA dialog pattern): the keyboard goes on where it was. Only if the focus was
 * lost with the dialog, so an action of the dialog that focuses something else wins.
 * Returns that element.
 */
export function useReturnFocus(): Element | null {
  // Read while rendering, before the dialog focuses one of its own fields.
  const [opener] = useState(focused);
  useEffect(
    () => () => {
      const now = document.activeElement;
      if (!(opener instanceof HTMLElement || opener instanceof SVGElement) || !opener.isConnected) return;
      if (now && now !== document.body && now.isConnected) return;
      opener.focus({ preventScroll: true });
    },
    [opener],
  );
  return opener;
}

/** Whether a modal dialog is open: the keys belong to it, not to the page behind it. */
export const modalOpen = () => topModal() !== null;

/** The modal dialog on top, which has the keys. */
export const topModal = () => [...document.querySelectorAll<HTMLElement>('[aria-modal="true"]')].pop() ?? null;

const focusable =
  'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [contenteditable="true"], [tabindex]';

/**
 * Tab stays in the open modal dialog (mockup E54), and in what is shown beside it
 * (data-beside-dialog, the help of "New connection"). One listener for all dialogs, see main.tsx.
 */
export function keepFocusInDialog(e: KeyboardEvent) {
  if (e.key !== "Tab" || e.defaultPrevented || e.ctrlKey || e.altKey || e.metaKey) return;
  const dialog = topModal();
  if (!dialog) return;
  const all = [dialog, ...document.querySelectorAll<HTMLElement>("[data-beside-dialog]")]
    .filter((root) => root === dialog || !dialog.contains(root))
    .flatMap((root) => [...root.querySelectorAll<HTMLElement>(focusable)])
    .filter((el) => el.tabIndex >= 0 && el.checkVisibility({ visibilityProperty: true }));
  if (all.length === 0) return e.preventDefault();
  const at = all.indexOf(document.activeElement as HTMLElement);
  // In between, the browser goes on by itself.
  if (at > 0 && at < all.length - 1) return;
  if (at === 0 && !e.shiftKey && all.length > 1) return;
  if (at === all.length - 1 && e.shiftKey && all.length > 1) return;
  e.preventDefault();
  (e.shiftKey ? all[all.length - 1] : all[0]).focus();
}
