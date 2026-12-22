import { useEffect, useState } from "react";

/**
 * Gives the focus back to the element that had it when a dialog opened, once the dialog is
 * closed (WAI-ARIA dialog pattern): the keyboard goes on where it was. Only if the focus was
 * lost with the dialog, so an action of the dialog that focuses something else wins.
 */
export function useReturnFocus() {
  // Read while rendering, before the dialog focuses one of its own fields.
  const [opener] = useState(() => document.activeElement);
  useEffect(
    () => () => {
      const now = document.activeElement;
      if (!(opener instanceof HTMLElement) || !opener.isConnected) return;
      if (now && now !== document.body && now.isConnected) return;
      opener.focus({ preventScroll: true });
    },
    [opener],
  );
}
