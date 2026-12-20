import { useReactFlow } from "@xyflow/react";
import { useState, type DragEvent } from "react";
import { paletteDrag, paletteMime, type Descriptor } from "../../catalog";
import { cannotInsert, newActionId, nodeHeight, nodeWidth, splitNote, type Workflow } from "../../workflow";
import type { ActionNodeType } from "../ActionNode";
import type { LinkEdgeType } from "../LinkEdge";
import type { GhostState } from "./Ghost";
import { middleOfLink, snap, type Positions } from "./graph";

/** The link under the pointer: its line or its symbol. */
function linkAt(e: DragEvent): string | null {
  for (const el of document.elementsFromPoint(e.clientX, e.clientY)) {
    const id = el.closest(".react-flow__edge")?.getAttribute("data-id") ?? /^link-(\d+)$/.exec(el.getAttribute("data-testid") ?? "")?.[1];
    if (id) return id;
  }
  return null;
}

/**
 * Dropping an action from the palette; a dashed card shows where it will be placed. Over a link the step goes
 * between its two ends (mockup E22): the link is highlighted and the card sits in its middle; a type that cannot
 * go there says why.
 */
export function usePaletteDrop(p: {
  workflow: Workflow;
  catalog: Map<string, Descriptor>;
  nodes: ActionNodeType[];
  edges: LinkEdgeType[];
  withLayout: (changed: Positions) => Positions;
  onAdd?: (action: { id: string; type: string }, positions: Positions) => void;
  onInsert?: (action: { id: string; type: string }, link: number, positions: Positions) => void;
}) {
  const { workflow, onAdd, onInsert } = p;
  const { screenToFlowPosition } = useReactFlow();
  const [ghost, setGhost] = useState<GhostState | null>(null);
  const dropPosition = (e: DragEvent) => {
    const at = screenToFlowPosition({ x: e.clientX, y: e.clientY });
    return { x: snap(at.x - nodeWidth / 2), y: snap(at.y - nodeHeight / 2) };
  };
  const middleOf = (link: string) => middleOfLink(p.nodes, p.edges, link);
  const onDragOver = (e: DragEvent) => {
    if (!onAdd || !e.dataTransfer.types.includes(paletteMime)) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = "copy";
    const type = paletteDrag.type;
    if (!type) return;
    const link = onInsert ? linkAt(e) : null;
    const l = link === null ? undefined : workflow.links?.[Number(link)];
    const middle = link === null ? null : middleOf(link);
    if (link === null || !l || !middle) return setGhost({ type, ...dropPosition(e) });
    const blocked = cannotInsert(workflow.kind ?? "workflow", type, p.catalog.get(type)?.category);
    if (blocked) return setGhost({ type, ...dropPosition(e), hint: { text: blocked, note: "Drop to place it on the canvas; the link stays as it is", blocked: true } });
    const id = newActionId(workflow, type);
    setGhost({ type, ...middle, link, hint: { text: `Drop to insert between ${l.from} and ${l.to}`, note: splitNote(workflow, l, id) ?? undefined } });
  };
  const onDrop = (e: DragEvent) => {
    const type = e.dataTransfer.getData(paletteMime);
    const link = ghost?.link;
    setGhost(null);
    if (!onAdd || !type) return;
    e.preventDefault();
    const id = newActionId(workflow, type);
    const middle = link === undefined ? null : middleOf(link);
    if (link !== undefined && middle && onInsert) return onInsert({ id, type }, Number(link), p.withLayout({ [id]: middle }));
    onAdd({ id, type }, p.withLayout({ [id]: dropPosition(e) }));
  };
  return { ghost, setGhost, onDragOver, onDrop };
}
