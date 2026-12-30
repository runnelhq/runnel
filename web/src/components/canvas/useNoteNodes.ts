import { useReactFlow } from "@xyflow/react";
import { useCallback, useEffect, useEffectEvent, useMemo, type RefObject } from "react";
import { noteWidth } from "../../layout";
import { matches, typing } from "../../shortcuts";
import type { NoteFields, Workflow } from "../../workflow";
import type { ActionNodeType } from "../ActionNode";
import type { CanvasNode, CanvasProps } from "../Canvas";
import type { NoteNodeData } from "../NoteNode";
import { modalOpen } from "../returnFocus";
import { noteNodes, snap } from "./graph";

/** The steps with the notes of the file (mockup E41); dragging a corner of a note writes only what it changed. */
export function useNoteNodes(workflow: Workflow, steps: ActionNodeType[], onSetNote: CanvasProps["onSetNote"]): CanvasNode[] {
  const onResize = useMemo<NoteNodeData["onResize"]>(
    () =>
      onSetNote &&
      ((index, from, to) => {
        // A height that follows the text stays that way unless the height was dragged.
        const fields: NoteFields = {};
        for (const f of ["x", "y", "width", "height"] as const) if (Math.round(to[f]) !== Math.round(from[f])) fields[f] = snap(to[f]);
        if (Object.keys(fields).length > 0) onSetNote(index, fields);
      }),
    [onSetNote],
  );
  return useMemo(() => [...noteNodes(workflow, onResize), ...steps], [workflow, onResize, steps]);
}

/**
 * Adds a note at a position (menu of the canvas) or in the middle of the canvas shown (button, key N on the
 * canvas unless a menu is open or something is typed).
 */
export function useAddNote(container: RefObject<HTMLDivElement | null>, menuOpen: boolean, onAddNote: CanvasProps["onAddNote"]) {
  const { screenToFlowPosition } = useReactFlow();
  const addNote = useCallback(
    (at?: { x: number; y: number }) => {
      const box = container.current?.getBoundingClientRect();
      if (!onAddNote || !box) return;
      const middle = screenToFlowPosition({ x: box.left + box.width / 2, y: box.top + box.height / 2 });
      onAddNote(at ?? { x: snap(middle.x - noteWidth / 2), y: snap(middle.y - 24) });
    },
    [container, onAddNote, screenToFlowPosition],
  );
  const onKey = useEffectEvent((e: KeyboardEvent) => {
    if (e.defaultPrevented || e.repeat || !onAddNote || !matches(e, "addNote") || typing(e.target) || modalOpen() || menuOpen) return;
    e.preventDefault(); // the letter must not reach the text of the note, which gets the focus
    addNote();
  });
  useEffect(() => {
    const listen = (e: KeyboardEvent) => onKey(e);
    window.addEventListener("keydown", listen);
    return () => window.removeEventListener("keydown", listen);
  }, []);
  return addNote;
}
