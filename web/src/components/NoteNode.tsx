import { NodeResizeControl, type ControlPosition, type Node, type NodeProps } from "@xyflow/react";
import { lazy, Suspense, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useProjectFiles } from "../files";
import { openFile } from "../reference";
import type { Note } from "../workflow";
import { InfoIcon, WarningIcon } from "./Icons";
import { useNoteText } from "./noteText";

// markdown-it is loaded only for files with notes.
const MarkdownBody = lazy(() => import("./MarkdownBody").then((m) => ({ default: m.MarkdownBody })));

export interface NoteNodeData extends Record<string, unknown> {
  index: number;
  note: Note;
  /** Called with the position and size before and after dragging a corner; missing: read only. */
  onResize?: (index: number, from: Box, to: Box) => void;
}

interface Box {
  x: number;
  y: number;
  width: number;
  height: number;
}

export type NoteNodeType = Node<NoteNodeData, "note">;

const corners: ControlPosition[] = ["top-left", "top-right", "bottom-left", "bottom-right"];

/** A note on the canvas (mockup E41): a card without shadow, tile and ports, behind the steps and links. */
export function NoteNode({ data, selected }: NodeProps<NoteNodeType>) {
  const { index, note } = data;
  const text = useNoteText(index, note.text);
  const names = useProjectFiles();
  const files = useMemo(() => new Set(names), [names]);
  // A text longer than the height that was set runs out.
  const box = useRef<HTMLDivElement>(null);
  const content = useRef<HTMLDivElement>(null);
  const [cut, setCut] = useState(false);
  useLayoutEffect(() => {
    const measure = () => setCut(!!note.height && content.current!.offsetHeight > box.current!.clientHeight + 1);
    const watch = new ResizeObserver(measure);
    watch.observe(box.current!);
    watch.observe(content.current!);
    return () => watch.disconnect();
  }, [note.height]);
  const from = useRef<Box | null>(null);
  const Sign = note.style === "warning" ? WarningIcon : note.style === "info" ? InfoIcon : null;
  return (
    <>
      <div
        data-testid={`note-${index}`}
        data-look={note.style || "plain"}
        className={"runnel-note" + (selected ? " outline-2 outline-offset-1 outline-node-selected" : "")}
        // Dragging a link moves the note.
        onDragStart={(e) => e.preventDefault()}
      >
        {Sign && <Sign width={15} height={15} className="absolute top-2.75 left-2.75" />}
        <div ref={box} className="h-full overflow-hidden">
          <div ref={content}>
            {text.trim() === "" ? (
              <span className="text-muted-foreground">Note</span>
            ) : (
              <Suspense fallback={<div className="whitespace-pre-wrap">{text}</div>}>
                {/* Links start at the project folder, like the paths of actions (ADR 0020). */}
                <MarkdownBody text={text} path="" files={files} onOpen={openFile} />
              </Suspense>
            )}
          </div>
        </div>
        {cut && <span className="runnel-note-cut">More in the properties</span>}
      </div>
      {selected &&
        data.onResize &&
        corners.map((c) => (
          <NodeResizeControl
            key={c}
            position={c}
            minWidth={80}
            minHeight={40}
            className="runnel-note-handle"
            onResizeStart={(_, p) => (from.current = { x: p.x, y: p.y, width: p.width, height: p.height })}
            onResizeEnd={(_, p) => from.current && data.onResize!(index, from.current, p)}
          />
        ))}
    </>
  );
}
