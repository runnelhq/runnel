import { useCallback } from "react";
import type { place } from "../../layout";
import type { CanvasNode, CanvasProps } from "../Canvas";
import type { Positions } from "./graph";

/** Positions of the steps to write after they were moved, together with the notes moved along (E41). */
export function useMoveNodes(nodes: CanvasNode[], computed: CanvasNode[], auto: ReturnType<typeof place>["auto"], onMove: CanvasProps["onMove"]) {
  /** Positions to write with a change: only the given ones, or all if the file has no complete layout. */
  const withLayout = useCallback(
    (changed: Positions): Positions => {
      if (auto === "none") return changed;
      const all: Positions = {};
      for (const n of nodes) if (n.type !== "note") all[n.id] = { x: Math.round(n.position.x), y: Math.round(n.position.y) };
      return { ...all, ...changed };
    },
    [auto, nodes],
  );
  const onNodeDragStop = useCallback(
    (_: unknown, __: unknown, dragged: CanvasNode[]) => {
      if (!onMove) return;
      const steps: Positions = {};
      const notes: { index: number; x: number; y: number }[] = [];
      for (const n of dragged) {
        const p = { x: Math.round(n.position.x), y: Math.round(n.position.y) };
        const before = computed.find((c) => c.id === n.id)?.position;
        const moved = !before || before.x !== p.x || before.y !== p.y;
        if (n.type !== "note") {
          if (moved || auto !== "none") steps[n.id] = p;
        } else if (moved) notes.push({ index: n.data.index, ...p });
      }
      const changed = Object.keys(steps).length > 0;
      if (changed || notes.length > 0) onMove(changed ? withLayout(steps) : {}, notes);
    },
    [onMove, auto, computed, withLayout],
  );
  return { withLayout, onNodeDragStop };
}
