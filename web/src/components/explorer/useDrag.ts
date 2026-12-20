import { useState } from "react";
import type { Entry } from "../../files";
import { dropTarget, type Drag } from "./tree";

/** Moving files and folders by dragging them onto folders (mockup E12); without changes rows cannot be dragged. */
export function useDrag(p: {
  changes: unknown;
  exists: (path: string) => boolean;
  hasUnsaved: (entry: Entry) => boolean;
  setProblem: (problem: string) => void;
  startMove: (from: string, to: string, rename: boolean) => Promise<void>;
}) {
  const { changes, exists, hasUnsaved, setProblem, startMove } = p;
  const [drag, setDrag] = useState<Drag | null>(null);
  const drop = (entry: Entry, dir: string) => {
    setDrag(null);
    const to = (dir ? dir + "/" : "") + entry.name;
    if (dropTarget(entry, dir) === null || hasUnsaved(entry)) return;
    if (exists(to)) return setProblem(`${to} already exists`);
    void startMove(entry.path, to, false);
  };
  const dragHandlers = changes
    ? {
        onStart: (entry: Entry, e: React.DragEvent) => {
          e.dataTransfer.effectAllowed = "move";
          e.dataTransfer.setData("text/plain", entry.path);
          // The hint next to the pointer replaces the picture of the row.
          const img = new Image();
          img.src = "data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7";
          e.dataTransfer.setDragImage(img, 0, 0);
          setDrag({ entry, over: null, x: e.clientX, y: e.clientY });
        },
        onOver: (dir: string, e: React.DragEvent) => {
          if (!drag) return;
          e.stopPropagation();
          const target = dropTarget(drag.entry, dir);
          if (target !== null) e.preventDefault();
          e.dataTransfer.dropEffect = target === null ? "none" : "move";
          if (drag.over !== target || Math.abs(drag.x - e.clientX) + Math.abs(drag.y - e.clientY) > 2) setDrag({ ...drag, over: target, x: e.clientX, y: e.clientY });
        },
        onDrop: (dir: string, e: React.DragEvent) => {
          e.preventDefault();
          e.stopPropagation();
          if (drag) drop(drag.entry, dir);
        },
        onEnd: () => setDrag(null),
      }
    : undefined;
  return { drag, dragHandlers };
}
