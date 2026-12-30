import { categoryColor, tileColor, type Descriptor } from "../../catalog";
import { effectiveJoin } from "../../join";
import { noteWidth, place } from "../../layout";
import type { LinkResults } from "../../links";
import { executorOutput, mappedName } from "../../mapping";
import type { RunView } from "../../run";
import type { StepSummary } from "../../stepdata";
import { closesCycle, kindOfLink, nodeWidth, pathIndex, problemsByAction, type Link, type Problem, type Workflow } from "../../workflow";
import type { ActionNodeType } from "../ActionNode";
import type { Selection } from "../Canvas";
import type { LinkEdgeType } from "../LinkEdge";
import type { NoteNodeData, NoteNodeType } from "../NoteNode";

/** The ends of a link being drawn or checked by React Flow. */
type Ends = { source: string; target: string; targetHandle?: string | null };

/** Grid the nodes snap to when moved (decision for mockup E6a). */
export const snapGrid: [number, number] = [8, 8];
export const snap = (v: number) => Math.round(v / snapGrid[0]) * snapGrid[0];

export type Positions = Record<string, { x: number; y: number }>;

/** Notes are nodes as well; ":" cannot be part of the id of a step. */
const noteId = (index: number) => `note:${index}`;

/** The nodes of a selection. */
export const nodeIds = (s: Selection | undefined): string[] => [...(s?.actions ?? []), ...(s?.notes ?? []).map(noteId)];

/** Splits ids of nodes into steps and the indexes of notes. */
export function splitNodes(ids: string[] = []): { actions: string[]; notes: number[] } {
  return { actions: ids.filter((id) => !id.startsWith("note:")), notes: ids.filter((id) => id.startsWith("note:")).map((id) => Number(id.slice(5))) };
}

/** The notes of a file as nodes (mockup E41): behind the steps and links, also when selected (React Flow then adds 1000). */
export const noteNodes = (workflow: Workflow, onResize: NoteNodeData["onResize"]): NoteNodeType[] =>
  (workflow.notes ?? []).map((note, index) => ({
    id: noteId(index),
    type: "note",
    position: { x: note.x, y: note.y },
    width: note.width || noteWidth,
    height: note.height || undefined,
    zIndex: -1001,
    ariaLabel: `Note: ${note.text.split("\n")[0].slice(0, 80)}`,
    data: { note, index, onResize },
  }));

export const sameSet = (a: Set<string>, b: string[]) => a.size === b.length && b.every((x) => a.has(x));

/** What the nodes and links of the canvas are made from. */
export interface GraphInput {
  workflow: Workflow;
  problems: Problem[];
  catalog: Map<string, Descriptor>;
  editable: boolean;
  onShowInYAML: (line: number) => void;
  problemsInPanel?: boolean;
  run?: RunView | null;
  preview?: unknown;
  stepData?: Map<string, StepSummary>;
  onShowData?: (id: string) => void;
  links?: LinkResults | null;
  defaultJoin?: string;
  renaming?: string | null;
  onRenaming?: (id: string | null) => void;
  finishRename: (from: string, to: string | null) => void;
}

/**
 * The nodes and links of the canvas for a workflow or pipeline with its problems and the run shown, and whether
 * (some) positions were arranged automatically.
 */
export function buildGraph(g: GraphInput): { computed: ActionNodeType[]; computedEdges: LinkEdgeType[]; auto: ReturnType<typeof place>["auto"] } {
  const { workflow, problems, catalog, editable, onShowInYAML, problemsInPanel, run, preview, stepData, onShowData, links, defaultJoin, renaming, onRenaming, finishRename } = g;
  const pipeline = workflow.kind === "pipeline";
  const { positions, auto } = place(workflow);
  const byAction = problemsByAction(workflow, problems);
  const ids = new Set((workflow.actions ?? []).map((a) => a.id));
  // A file with duplicate ids is shown with the first of them only (the problem is reported).
  const unique = (workflow.actions ?? []).filter((a, i, all) => a.id && all.findIndex((b) => b.id === a.id) === i);
  // Transforms with an info link, and links with an error (drawn red, mockup S23b).
  const withInfo = new Set((workflow.links ?? []).filter((l) => pipeline && l.type === "info").map((l) => l.to));
  const badLinks = new Set(problems.filter((p) => p.severity === "error").map((p) => pathIndex(p.path, "links")));
  const computed: ActionNodeType[] = unique.map((a) => {
    const d = catalog.get(a.type);
    return {
      id: a.id,
      type: "action",
      position: positions.get(a.id) ?? { x: 0, y: 0 },
      data: {
        id: a.id,
        type: a.type,
        join: a.join && a.join !== effectiveJoin(undefined, defaultJoin) ? a.join : undefined,
        copies: a.copies,
        mapped: pipeline ? (mappedName(a) ?? undefined) : undefined,
        forEach: !!a.forEach,
        parallel: a.parallel,
        noInput: pipeline && d?.category === "input",
        info: !pipeline ? undefined : withInfo.has(a.id) ? "port" : d?.infoInput ? (editable ? "missing" : "port") : undefined,
        color: d ? tileColor(d) : catalog.size === 0 ? categoryColor.general : undefined,
        problems: byAction.get(a.id) ?? [],
        onShowInYAML,
        problemsInPanel,
        run: run?.actions[a.id],
        stepData: stepData?.has(a.id) && onShowData ? { entries: stepData.get(a.id)!.entries, onShow: () => onShowData(a.id) } : undefined,
        connectable: editable,
        onStartRename: editable ? () => onRenaming?.(a.id) : undefined,
        rename: renaming === a.id ? { taken: ids, onDone: (to: string | null) => finishRename(a.id, to) } : undefined,
      },
    };
  });
  const byId = new Map(unique.map((a) => [a.id, a.type]));
  const actionOf = new Map(unique.map((a) => [a.id, a]));
  const computedEdges: LinkEdgeType[] = (workflow.links ?? [])
    .map((l, i) => ({ l, i }))
    .filter(({ l }) => ids.has(l.from) && ids.has(l.to))
    .map(({ l, i }) => ({
      id: `${i}`,
      source: l.from,
      target: l.to,
      targetHandle: pipeline && l.type === "info" ? "info" : undefined,
      type: "link",
      selectable: editable,
      data: {
        kind: kindOfLink(l),
        when: l.when,
        loop: l.loop,
        disabled: l.disabled,
        flow: !pipeline && run?.actions[l.to]?.status === "running" && links?.links.get(i)?.result === "followed",
        outcome: pipeline ? undefined : links?.links.get(i),
        derived: links?.derived,
        notInRun: !pipeline && !!run?.history && (!run.actions[l.from] || !run.actions[l.to]),
        rows: pipeline ? run?.linkRows[i] : undefined,
        preview: !!preview,
        infoTarget: pipeline && !!catalog.get(byId.get(l.to) ?? "")?.infoInput,
        // The links of an executor: the output on data links, the menu chooses it (mockup S56b, states executor and exlink).
        executor: pipeline && executorOutput(actionOf.get(l.from), l.to) !== null ? actionOf.get(l.from)!.type : undefined,
        output: pipeline && l.type !== "error" && l.type !== "info" ? (executorOutput(actionOf.get(l.from), l.to) ?? undefined) : undefined,
        invalid: badLinks.has(i),
      },
    }));
  return { computed, computedEdges, auto };
}

/** The middle of a link, as the position of a card on the grid. */
export function middleOfLink(nodes: { id: string; position: { x: number; y: number } }[], edges: { id: string; source: string; target: string }[], link: string) {
  const edge = edges.find((x) => x.id === link);
  const a = nodes.find((n) => n.id === edge?.source)?.position;
  const b = nodes.find((n) => n.id === edge?.target)?.position;
  if (!a || !b) return null;
  return { x: snap((a.x + nodeWidth + b.x) / 2 - nodeWidth / 2), y: snap((a.y + b.y) / 2) };
}

/** A new link may connect these actions: not to itself, and in pipelines no second link per pair, no cycle and one info link per transform (S23b). */
export function canConnect(workflow: Workflow, c: Ends): boolean {
  if (c.source === c.target) return false;
  const links = workflow.links ?? [];
  if (workflow.kind === "pipeline")
    return (
      !links.some((l) => l.from === c.source && l.to === c.target) &&
      !closesCycle(workflow, c.source, c.target) &&
      !(c.targetHandle === "info" && links.some((l) => l.to === c.target && l.type === "info"))
    );
  return !links.some((l) => l.from === c.source && l.to === c.target && kindOfLink(l) === "success");
}

/**
 * The link drawn from an output to an input: in pipelines a data link, or an info link on the info port (mockup
 * S23b); in workflows a loop link when it goes back to an earlier action (decision for mockup E6b).
 */
export function newLink(workflow: Workflow, c: Ends): Link {
  if (workflow.kind === "pipeline") return { from: c.source, to: c.target, type: c.targetHandle === "info" ? "info" : "data" };
  return { from: c.source, to: c.target, ...(closesCycle(workflow, c.source, c.target) ? { loop: true } : {}) };
}

/** Where the card of a link goes in the container: below its sign, or above it in the lower half of the canvas. */
export function cardPlace(box: { left: number; top: number; bottom: number; width: number; height: number }, at: { left: number; top: number; bottom: number }) {
  const left = Math.max(8, Math.min(at.left - box.left - 40, box.width - 428));
  return at.bottom - box.top < box.height / 2 ? { left, top: at.bottom - box.top + 8 } : { left, bottom: box.bottom - at.top + 8 };
}
