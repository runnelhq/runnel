import dagre from "@dagrejs/dagre";
import { nodeHeight, nodeWidth, type Note, type Workflow } from "./workflow";

// Positions of the steps on the canvas; apart from workflow.ts, so that dagre is loaded with the canvas.

export interface Placement {
  positions: Map<string, { x: number; y: number }>;
  /** Set when positions were computed because the file has no (complete) layout. */
  auto: "none" | "all" | "some";
}

/** Width of a note without its own (mockup E41). */
export const noteWidth = 240;

/** The height of a note; without one of its own an estimate from the length of its text. */
export function noteHeight(n: Note): number {
  if (n.height) return n.height;
  const chars = ((n.width || noteWidth) - 40) / 6;
  return 28 + n.text.split("\n").reduce((sum, line) => sum + 20 * Math.max(1, Math.ceil(line.length / chars)), 0);
}

/**
 * Positions of all actions: from the layout block (pixels, top-left corner), or
 * arranged automatically from left to right if the file has no layout for some actions.
 */
export function place(wf: Workflow): Placement {
  const actions = wf.actions ?? [];
  const layout = wf.layout ?? {};
  const missing = actions.filter((a) => !layout[a.id]);
  const positions = new Map<string, { x: number; y: number }>();
  if (missing.length === 0) {
    for (const a of actions) positions.set(a.id, layout[a.id]);
    return { positions, auto: "none" };
  }

  const g = new dagre.graphlib.Graph();
  g.setGraph({ rankdir: "LR", nodesep: 48, ranksep: 64, marginx: 40, marginy: 40 });
  g.setDefaultEdgeLabel(() => ({}));
  for (const a of actions) g.setNode(a.id, { width: nodeWidth, height: nodeHeight });
  for (const l of wf.links ?? []) {
    if (!l.loop && g.hasNode(l.from) && g.hasNode(l.to)) g.setEdge(l.from, l.to);
  }
  dagre.layout(g);
  // Without a layout the steps begin below the notes, which keep their positions (decision for mockup E41).
  const below = missing.length === actions.length ? Math.max(0, ...(wf.notes ?? []).map((n) => Math.ceil((n.y + noteHeight(n)) / 8) * 8)) : 0;
  for (const a of actions) {
    const n = g.node(a.id);
    positions.set(a.id, layout[a.id] ?? { x: Math.round(n.x - nodeWidth / 2), y: Math.round(n.y - nodeHeight / 2) + below });
  }
  return { positions, auto: missing.length === actions.length ? "all" : "some" };
}
