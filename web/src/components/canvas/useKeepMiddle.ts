import { useReactFlow } from "@xyflow/react";
import { useEffect, type RefObject } from "react";

/** When the panel below opens or closes (e.g. the tab "Data", mockup E23), the middle of the canvas stays in the middle. */
export function useKeepMiddle(container: RefObject<HTMLDivElement | null>) {
  const { getViewport, setViewport } = useReactFlow();
  useEffect(() => {
    const el = container.current;
    if (!el) return;
    let height = el.clientHeight;
    const observer = new ResizeObserver(() => {
      const next = el.clientHeight;
      if (height > 0 && next > 0 && next !== height) {
        const v = getViewport();
        void setViewport({ ...v, y: v.y + (next - height) / 2 });
      }
      height = next;
    });
    observer.observe(el);
    return () => observer.disconnect();
  }, [container, getViewport, setViewport]);
}
