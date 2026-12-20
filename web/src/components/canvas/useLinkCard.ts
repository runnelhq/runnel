import { useCallback, useState, type CSSProperties, type RefObject } from "react";
import { cardPlace } from "./graph";

/** The legend of the link results hidden with × (mockup E23d), remembered by the browser. */
const legendKey = "runnel.canvas.legend";

/** The card of a link's result (mockup E23d, state link), placed below its sign in the container, and the legend. */
export function useLinkCard(container: RefObject<HTMLDivElement | null>, selectOnly: (actions: string[], links: number[]) => void, closeMenu: () => void) {
  const [card, setCard] = useState<{ index: number; style: CSSProperties } | null>(null);
  const [legend, setLegend] = useState(() => {
    try {
      return localStorage.getItem(legendKey) !== "hidden";
    } catch {
      return true;
    }
  });
  const showLegend = (on: boolean) => {
    setLegend(on);
    try {
      localStorage.setItem(legendKey, on ? "shown" : "hidden");
    } catch {
      // only a convenience
    }
  };
  const openCard = useCallback(
    (index: number) => {
      const id = String(index);
      selectOnly([], [index]);
      closeMenu();
      requestAnimationFrame(() => {
        const box = container.current?.getBoundingClientRect();
        const at = (container.current?.querySelector(`[data-testid="link-outcome-${id}"]`) ?? container.current?.querySelector(`[data-testid="link-${id}"]`))?.getBoundingClientRect();
        setCard({ index, style: box && at ? cardPlace(box, at) : { left: 16, top: 16 } });
      });
    },
    [container, selectOnly, closeMenu],
  );
  return { card, setCard, legend, showLegend, openCard };
}
