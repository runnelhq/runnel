import { useCallback, useEffect, useEffectEvent, useMemo, useRef, useState, type DragEvent, type MouseEvent as ReactMouseEvent, type CSSProperties, type ReactNode, type RefObject } from "react";
import { keyHint } from "../shortcuts";
import {
  Background,
  BackgroundVariant,
  Panel,
  ReactFlow,
  ReactFlowProvider,
  ViewportPortal,
  useEdgesState,
  useNodesState,
  useReactFlow,
  useViewport,
  type Connection,
  type ConnectionLineComponentProps,
  type EdgeTypes,
  type NodeTypes,
} from "@xyflow/react";
import { categoryColor, compositeFile, isComposite, paletteDrag, paletteMime, tileColor, useCatalog } from "../catalog";
import { openFile } from "../reference";
import {
  cannotInsert,
  closesCycle,
  kindOfLink,
  newActionId,
  nodeHeight,
  pathIndex,
  nodeWidth,
  problemsByAction,
  splitNote,
  type Link,
  type Problem,
  type Workflow,
} from "../workflow";
import { place } from "../layout";
import type { RunView } from "../run";
import type { LinkResults } from "../links";
import type { StepSummary } from "../stepdata";
import { ActionNode, type ActionNodeType } from "./ActionNode";
import { ActionIcon, CompositeIcon, CopyIcon, CutIcon, EyeIcon, FitIcon, LayoutIcon, MinusIcon, PasteIcon, PlusIcon, TrashIcon } from "./Icons";
import { LinkEdge, linkPath, pipelineKinds, type LinkEdgeType } from "./LinkEdge";
import type { SettableKind } from "./LinkKinds";
import { Legend, LinkCard } from "./LinkResults";
import { effectiveJoin } from "../join";

const nodeTypes: NodeTypes = { action: ActionNode };
const edgeTypes: EdgeTypes = { link: LinkEdge };

/** Grid the nodes snap to when moved (decision for mockup E6a). */
/** The legend of the link results hidden with × (mockup E23d), remembered by the browser. */
const legendKey = "runnel.canvas.legend";

export const snapGrid: [number, number] = [8, 8];
// Stable key lists: React Flow re-registers its key handlers whenever these change.
const deleteKeys = ["Delete", "Backspace"];
const multiSelectionKeys = ["Control", "Meta"];
const snap = (v: number) => Math.round(v / snapGrid[0]) * snapGrid[0];

type Positions = Record<string, { x: number; y: number }>;

/** Selected actions (ids) and links (index in the list of links). */
export interface Selection {
  actions: string[];
  links: number[];
}

const sameSet = (a: Set<string>, b: string[]) => a.size === b.length && b.every((x) => a.has(x));

export interface CanvasProps {
  workflow: Workflow;
  problems: Problem[];
  onShowInYAML: (line: number) => void;
  /** Called with the new positions after nodes were moved (all positions if the file has no complete layout). */
  onMove?: (positions: Positions) => void;
  /** Called with the ids of the actions and the indexes of the links to delete (Delete key, link menu). */
  onDelete?: (ids: string[], links: number[]) => void;
  /** Called when an action was dropped from the palette, with its position (and all others if the layout is incomplete). */
  onAdd?: (action: { id: string; type: string }, positions: Positions) => void;
  /** Called when an action id was changed. */
  onRename?: (from: string, to: string) => void;
  /** Called with a new link drawn from an output to an input. */
  onConnect?: (link: Link) => void;
  /**
   * Called when a step is put between the two ends of a link (mockup E22: dropped from the
   * palette onto the link, or "Insert step…" in the link menu), with its position.
   */
  onInsert?: (action: { id: string; type: string }, link: number, positions: Positions) => void;
  /** Called when the kind of a link was chosen in the link menu. */
  onLinkKind?: (index: number, when: SettableKind) => void;
  /** Called with the selected actions and links. */
  onSelect?: (selection: Selection) => void;
  /** Selects these actions and links, e.g. after renaming in the properties panel or from the problems. */
  selection?: Selection;
  /** The properties panel is shown and lists the problems of the selected action. */
  problemsInPanel?: boolean;
  /** The current or last run, shown as status at the actions and links (mockup E8). */
  run?: RunView | null;
  /** Actions with data in the run shown (mockup E23), and how to show the data of one. */
  stepData?: Map<string, StepSummary>;
  onShowData?: (id: string) => void;
  /** Workflows: the result of each link in the run shown (mockup E23d). */
  links?: LinkResults | null;
  /** Selects a link and opens the card of its result, e.g. "Show link" in the tab "Data"; seq changes with every request. */
  card?: { index: number; seq: number } | null;
  /** "Open in the expression editor" on the card of a link. */
  onOpenExpression?: (index: number) => void;
  /** The run shown is a data preview (S44): record counts are drawn dashed, and a hint says up to which transform it ran. */
  preview?: { upTo: string; limit: number; onClose: () => void } | null;
  /** Copy or cut the given actions (context menu, E16). */
  onClipboard?: (op: "copy" | "cut", ids: string[]) => void;
  /** "Save as building block…" for the given actions (context menu, E45); workflows only. */
  onExtract?: (ids: string[]) => void;
  /** Paste at the given position (context menu); null without a position. */
  onPaste?: (at: { x: number; y: number } | null) => void;
  /** Something was copied, so the context menu offers Paste. */
  canPaste?: boolean;
  /** Is kept at the position of the mouse on the canvas (null outside), for pasting with Ctrl+V. */
  pointer?: RefObject<{ x: number; y: number } | null>;
  /** Id of the action whose id is being edited. */
  renaming?: string | null;
  onRenaming?: (id: string | null) => void;
  /** Workflows: settings.defaultJoin of project.yaml; a join that differs from it shows as a chip (mockup E26). */
  defaultJoin?: string;
}

/**
 * Canvas of a workflow (mockups E5, E6a, E6b). When editable, nodes can be moved
 * (snapping to 8 px), selected (Ctrl+click, Shift+drag for a selection box), deleted,
 * renamed (double-click on the id) and connected (drag from an output to an input);
 * actions are added by dropping them from the palette, and a click on a link opens
 * its menu (kind, delete).
 */
export function Canvas(props: CanvasProps) {
  return (
    <ReactFlowProvider>
      <Graph {...props} />
    </ReactFlowProvider>
  );
}

/** The middle of a link, as the position of a card on the grid. */
function middleOfLink(nodes: { id: string; position: { x: number; y: number } }[], edges: { id: string; source: string; target: string }[], link: string) {
  const edge = edges.find((x) => x.id === link);
  const a = nodes.find((n) => n.id === edge?.source)?.position;
  const b = nodes.find((n) => n.id === edge?.target)?.position;
  if (!a || !b) return null;
  return { x: snap((a.x + nodeWidth + b.x) / 2 - nodeWidth / 2), y: snap((a.y + b.y) / 2) };
}

function Graph(props: CanvasProps) {
  const { workflow, problems, onShowInYAML, onMove, onDelete, onAdd, onRename, onConnect, onLinkKind, renaming, onRenaming, onSelect, selection, problemsInPanel, run, preview } =
    props;
  const { onClipboard, onPaste, canPaste, pointer, onInsert, stepData, onShowData, links, defaultJoin } = props;
  const pipeline = workflow.kind === "pipeline";
  const catalog = useCatalog(workflow.kind);
  const editable = onMove !== undefined;
  const { screenToFlowPosition, getViewport, setViewport } = useReactFlow();
  const [menu, setMenu] = useState<string | null>(null);
  // Context menu of the selection or the free canvas (E16): position in the container and on the canvas.
  const [context, setContext] = useState<{ x: number; y: number; at: { x: number; y: number }; ids: string[] } | null>(null);
  const container = useRef<HTMLDivElement>(null);
  // When the panel below opens or closes (e.g. the tab "Data", mockup E23), the middle of the canvas stays in the middle.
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
  }, [getViewport, setViewport]);
  const [ghost, setGhost] = useState<GhostState | null>(null);
  // Starts with the selection of the file view, e.g. when switching back from the YAML view.
  const selectedRef = useRef(new Set<string>(props.selection?.actions ?? []));
  const selectedLinksRef = useRef(new Set<string>((props.selection?.links ?? []).map(String)));

  const finishRename = useCallback(
    (from: string, to: string | null) => {
      onRenaming?.(null);
      if (to && to !== from) {
        selectedRef.current = new Set([to]);
        onRename?.(from, to);
      }
    },
    [onRenaming, onRename],
  );

  const { computed, computedEdges, auto } = useMemo(() => {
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
          invalid: badLinks.has(i),
        },
      }));
    return { computed, computedEdges, auto };
  }, [workflow, pipeline, problems, catalog, onShowInYAML, problemsInPanel, run, preview, editable, renaming, onRenaming, finishRename, stepData, onShowData, links, defaultJoin]);

  // Local node and edge state for dragging and selection; it follows the workflow and keeps the selection.
  // The nodes start with the current selection, so that React Flow does not report an empty one first.
  const [nodes, setNodes, onNodesChange] = useNodesState<ActionNodeType>(
    computed.map((n) => ({ ...n, selected: selectedRef.current.has(n.id) })),
  );
  const [edges, setEdges, onEdgesChange] = useEdgesState<LinkEdgeType>(
    computedEdges.map((e) => ({ ...e, selected: selectedLinksRef.current.has(e.id) })),
  );
  useEffect(() => {
    if (renaming) selectedRef.current = new Set([renaming]);
    setNodes((ns) => {
      // React Flow selects on pointerdown and reports it only after the next render: a workflow
      // arriving in between (an edit applied on the blur of a field) must not drop that click.
      // The selection of the shown nodes counts unless one of them is gone (renamed, deleted).
      const shown = ns.filter((n) => n.selected).map((n) => n.id);
      const keep = !renaming && shown.every((id) => computed.some((n) => n.id === id));
      const selected = keep ? new Set(shown) : selectedRef.current;
      return computed.map((n) => ({ ...n, selected: selected.has(n.id) }));
    });
  }, [computed, renaming, setNodes]);
  useEffect(() => {
    if (!selection) return;
    const links = selection.links.map(String);
    if (!sameSet(selectedLinksRef.current, links) && links.every((id) => computedEdges.some((e) => e.id === id))) {
      selectedLinksRef.current = new Set(links);
      setEdges((es) => es.map((e) => ({ ...e, selected: selectedLinksRef.current.has(e.id) })));
    }
    // A renamed action is selected once the workflow with its new id has arrived.
    if (sameSet(selectedRef.current, selection.actions) || !selection.actions.every((id) => computed.some((n) => n.id === id))) return;
    selectedRef.current = new Set(selection.actions);
    setNodes((ns) => ns.map((n) => ({ ...n, selected: selectedRef.current.has(n.id) })));
  }, [selection, computed, computedEdges, setNodes, setEdges]);
  // Links are identified by their index; a selected link stays selected while it connects the same actions.
  const prevEdges = useRef(computedEdges);
  useEffect(() => {
    const before = prevEdges.current;
    prevEdges.current = computedEdges;
    for (const id of [...selectedLinksRef.current]) {
      const a = before.find((e) => e.id === id);
      const b = computedEdges.find((e) => e.id === id);
      if (!a || !b || a.source !== b.source || a.target !== b.target) selectedLinksRef.current.delete(id);
    }
    setEdges(computedEdges.map((e) => ({ ...e, selected: selectedLinksRef.current.has(e.id) })));
    setMenu(null);
  }, [computedEdges, setEdges]);

  // React Flow reports an empty selection once when it starts, before it shows the nodes
  // selected above; that report would drop the selection kept while the YAML view was shown.
  const started = useRef(false);
  const onSelectionChange = useCallback(
    ({ nodes, edges }: { nodes: { id: string }[]; edges: { id: string }[] }) => {
      const ids = nodes.map((n) => n.id);
      const links = edges.map((e) => e.id);
      if (!started.current) {
        started.current = true;
        if (ids.length === 0 && links.length === 0) return;
      }
      const same = sameSet(selectedRef.current, ids) && sameSet(selectedLinksRef.current, links);
      selectedRef.current = new Set(ids);
      selectedLinksRef.current = new Set(links);
      if (!same) onSelect?.({ actions: ids, links: links.map(Number) });
    },
    [onSelect],
  );

  /** Positions to write with a change: only the given ones, or all if the file has no complete layout. */
  const withLayout = useCallback(
    (changed: Positions): Positions => {
      if (auto === "none") return changed;
      const all: Positions = {};
      for (const n of nodes) all[n.id] = { x: Math.round(n.position.x), y: Math.round(n.position.y) };
      return { ...all, ...changed };
    },
    [auto, nodes],
  );

  const onNodeDragStop = useCallback(
    (_: unknown, __: unknown, dragged: ActionNodeType[]) => {
      if (!onMove) return;
      const moved: Positions = {};
      for (const n of dragged) moved[n.id] = { x: Math.round(n.position.x), y: Math.round(n.position.y) };
      const changed = Object.entries(moved).some(([id, p]) => {
        const before = computed.find((c) => c.id === id)?.position;
        return auto !== "none" || !before || before.x !== p.x || before.y !== p.y;
      });
      if (changed) onMove(withLayout(moved));
    },
    [onMove, auto, computed, withLayout],
  );

  // Dropping an action from the palette; a dashed card shows where it will be placed.
  const dropPosition = (e: DragEvent) => {
    const p = screenToFlowPosition({ x: e.clientX, y: e.clientY });
    return { x: snap(p.x - nodeWidth / 2), y: snap(p.y - nodeHeight / 2) };
  };
  // Over a link the step goes between its two ends (mockup E22): the link is highlighted
  // and the card sits in its middle; a type that cannot go there says why.
  const linkAt = (e: DragEvent): string | null => {
    if (!onInsert) return null;
    for (const el of document.elementsFromPoint(e.clientX, e.clientY)) {
      // the line of the link, or its symbol
      const id = el.closest(".react-flow__edge")?.getAttribute("data-id") ?? /^link-(\d+)$/.exec(el.getAttribute("data-testid") ?? "")?.[1];
      if (id) return id;
    }
    return null;
  };
  const middleOf = (link: string) => middleOfLink(nodes, edges, link);
  const onDragOver = (e: DragEvent) => {
    if (!onAdd || !e.dataTransfer.types.includes(paletteMime)) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = "copy";
    const type = paletteDrag.type;
    if (!type) return;
    const link = linkAt(e);
    const l = link === null ? undefined : workflow.links?.[Number(link)];
    const middle = link === null ? null : middleOf(link);
    if (link === null || !l || !middle) return setGhost({ type, ...dropPosition(e) });
    const blocked = cannotInsert(workflow.kind ?? "workflow", type, catalog.get(type)?.category);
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
    if (link !== undefined && middle && onInsert) return onInsert({ id, type }, Number(link), withLayout({ [id]: middle }));
    onAdd({ id, type }, withLayout({ [id]: dropPosition(e) }));
  };
  /** "Insert step…" in the link menu: the chosen type in the middle of the link. */
  const insertInto = useCallback(
    (link: string, type: string) => {
      setMenu(null);
      const middle = middleOfLink(nodes, edges, link);
      if (!onInsert || !middle) return;
      const id = newActionId(workflow, type);
      onInsert({ id, type }, Number(link), withLayout({ [id]: middle }));
    },
    [onInsert, workflow, withLayout, nodes, edges],
  );
  /** Types the link menu offers to insert (mockup E22): the palette without those that cannot go between two steps. */
  const insertable = useMemo(
    () =>
      [...catalog.values()]
        .filter((d) => !d.internal && !cannotInsert(workflow.kind ?? "workflow", d.type, d.category))
        .sort((a, b) => a.label.localeCompare(b.label)),
    [catalog, workflow.kind],
  );

  /** The file that defines a step that is a composite action (mockup E44a), or null. */
  const definitionOf = (id: string) => {
    const type = workflow.actions?.find((a) => a.id === id)?.type;
    return type && isComposite(type) && catalog.has(type) ? compositeFile(type) : null;
  };

  const openContext = (e: ReactMouseEvent | MouseEvent, ids: string[]) => {
    e.preventDefault();
    if (!editable || !onClipboard) return;
    const box = container.current?.getBoundingClientRect();
    const p = screenToFlowPosition({ x: e.clientX, y: e.clientY });
    setMenu(null);
    setContext({ x: e.clientX - (box?.left ?? 0), y: e.clientY - (box?.top ?? 0), at: { x: snap(p.x), y: snap(p.y) }, ids });
  };
  // A right click on an action that is not selected selects it alone.
  const onNodeContextMenu = (e: ReactMouseEvent, node: { id: string }) => {
    let ids = [...selectedRef.current];
    if (!selectedRef.current.has(node.id)) {
      ids = [node.id];
      selectedRef.current = new Set(ids);
      selectedLinksRef.current = new Set();
      setNodes((ns) => ns.map((n) => ({ ...n, selected: n.id === node.id })));
      setEdges((es) => es.map((x) => ({ ...x, selected: false })));
      onSelect?.({ actions: ids, links: [] });
    }
    openContext(e, ids);
  };
  useEffect(() => {
    if (!context) return;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setContext(null);
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [context]);

  const isValidConnection = useCallback(
    (c: Connection | LinkEdgeType) => {
      if (c.source === c.target) return false;
      const links = workflow.links ?? [];
      // Records only flow forward: a pipeline takes one link per pair and no link that closes a cycle,
      // and one info link per transform (S23b).
      if (pipeline)
        return (
          !links.some((l) => l.from === c.source && l.to === c.target) &&
          !closesCycle(workflow, c.source, c.target) &&
          !(c.targetHandle === "info" && links.some((l) => l.to === c.target && l.type === "info"))
        );
      return !links.some((l) => l.from === c.source && l.to === c.target && kindOfLink(l) === "success");
    },
    [workflow, pipeline],
  );
  const connect = useCallback(
    (c: Connection) => {
      if (!onConnect || !c.source || !c.target) return;
      // New pipeline links are data links, those dropped on the info port info links (mockup S23b);
      // their type is changed in the link menu.
      if (pipeline) return onConnect({ from: c.source, to: c.target, type: c.targetHandle === "info" ? "info" : "data" });
      // A link back to an earlier action is a loop link (decision for mockup E6b).
      onConnect({ from: c.source, to: c.target, ...(closesCycle(workflow, c.source, c.target) ? { loop: true } : {}) });
    },
    [onConnect, workflow, pipeline],
  );

  // The card of a link's result (mockup E23d, state link), placed below its sign in the container.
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
      selectedRef.current = new Set();
      selectedLinksRef.current = new Set([id]);
      setNodes((ns) => ns.map((n) => ({ ...n, selected: false })));
      setEdges((es) => es.map((e) => ({ ...e, selected: e.id === id })));
      onSelect?.({ actions: [], links: [index] });
      setMenu(null);
      requestAnimationFrame(() => {
        const box = container.current?.getBoundingClientRect();
        const at = (container.current?.querySelector(`[data-testid="link-outcome-${id}"]`) ?? container.current?.querySelector(`[data-testid="link-${id}"]`))?.getBoundingClientRect();
        if (!box || !at) return setCard({ index, style: { left: 16, top: 16 } });
        const left = Math.max(8, Math.min(at.left - box.left - 40, box.width - 428));
        // Below the sign, or above it in the lower half of the canvas.
        const style = at.bottom - box.top < box.height / 2 ? { left, top: at.bottom - box.top + 8 } : { left, bottom: box.bottom - at.top + 8 };
        setCard({ index, style });
      });
    },
    [onSelect, setNodes, setEdges],
  );
  const showCard = useEffectEvent(() => {
    if (props.card) openCard(props.card.index);
  });
  useEffect(() => showCard(), [props.card?.seq]);
  const cardOutcome = card ? links?.links.get(card.index) : undefined;
  const cardLink = card ? workflow.links?.[card.index] : undefined;

  const openMenu = useCallback(
    (id: string) => {
      setEdges((es) => es.map((e) => ({ ...e, selected: e.id === id })));
      setMenu(id);
    },
    [setEdges],
  );
  useEffect(() => {
    if (!menu) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") return setMenu(null);
      if (e.target instanceof HTMLInputElement) return; // the search of "Insert step…"
      // In a pipeline, D, E and I choose the type of the link (mockups S25a and S23b, state "link").
      const kind = pipeline && !e.ctrlKey && !e.metaKey && !e.altKey && pipelineKinds.find(([, , key]) => key?.toLowerCase() === e.key.toLowerCase())?.[0];
      const edge = edges.find((x) => x.id === menu);
      // Info only for transforms that take lookup data (mockup S23b).
      if (!kind || (kind === "info" && !edge?.data?.infoTarget)) return;
      e.preventDefault();
      setMenu(null);
      if (edge && edge.data?.kind !== kind) onLinkKind?.(Number(menu), kind);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [menu, pipeline, edges, onLinkKind]);

  const shownEdges = useMemo(
    () =>
      edges.map((e) => ({
        ...e,
        data: {
          ...e.data!,
          menu: editable && menu === e.id,
          onOpenMenu: editable ? () => openMenu(e.id) : undefined,
          onKind: (when: SettableKind) => {
            setMenu(null);
            if (when !== e.data?.kind) onLinkKind?.(Number(e.id), when);
          },
          onDelete: () => {
            setMenu(null);
            onDelete?.([], [Number(e.id)]);
          },
          onOutcome: () => openCard(Number(e.id)),
          cardOpen: card?.index === Number(e.id),
          dropTarget: ghost?.link === e.id,
          insertable: onInsert ? insertable : undefined,
          onInsert: (type: string) => insertInto(e.id, type),
        },
      })),
    [edges, editable, menu, openMenu, onLinkKind, onDelete, ghost?.link, onInsert, insertable, insertInto, openCard, card?.index],
  );

  return (
    <div
      ref={container}
      className="runnel-canvas @container relative min-h-0 flex-1"
      data-testid="canvas"
      onMouseMove={(e) => {
        if (pointer) pointer.current = screenToFlowPosition({ x: e.clientX, y: e.clientY });
      }}
      onMouseLeave={() => {
        if (pointer) pointer.current = null;
      }}
      onDragOver={onDragOver}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setGhost(null);
      }}
      onDrop={onDrop}
    >
      <ReactFlow
        nodes={nodes}
        edges={shownEdges}
        nodeTypes={nodeTypes}
        edgeTypes={edgeTypes}
        onNodesChange={onNodesChange}
        onEdgesChange={onEdgesChange}
        onSelectionChange={onSelectionChange}
        onNodeDragStop={onNodeDragStop}
        onDelete={({ nodes: ns, edges: es }) => {
          const ids = new Set(ns.map((n) => n.id));
          // Links of deleted actions are removed with them.
          const links = es.filter((e) => !ids.has(e.source) && !ids.has(e.target)).map((e) => Number(e.id));
          if (ids.size > 0 || links.length > 0) onDelete?.([...ids], links);
        }}
        onConnect={connect}
        isValidConnection={isValidConnection}
        connectionLineComponent={pipeline ? DataConnectionLine : ConnectionLine}
        onEdgeClick={(_, e) => editable && openMenu(e.id)}
        onPaneClick={() => {
          setMenu(null);
          setContext(null);
          setCard(null);
        }}
        onNodeClick={() => {
          setMenu(null);
          setContext(null);
        }}
        onNodeContextMenu={onNodeContextMenu}
        onNodeDoubleClick={(_, node) => {
          const file = definitionOf(node.id);
          if (file) openFile(file);
        }}
        onSelectionContextMenu={(e, ns) => openContext(e, ns.map((n) => n.id))}
        onPaneContextMenu={(e) => openContext(e, [])}
        onMoveStart={() => {
          setContext(null);
          setCard(null);
        }}
        nodesDraggable={editable}
        nodesConnectable={editable}
        elementsSelectable
        snapToGrid
        snapGrid={snapGrid}
        deleteKeyCode={editable ? deleteKeys : null}
        multiSelectionKeyCode={multiSelectionKeys}
        selectionKeyCode="Shift"
        zoomOnDoubleClick={false}
        fitView
        fitViewOptions={{ padding: 0.15, maxZoom: 1 }}
        minZoom={0.2}
        maxZoom={2}
      >
        <Background variant={BackgroundVariant.Dots} gap={16} size={2} />
        <Controls />
        {!pipeline && links && [...links.links.values()].some((o) => o.result && !o.disabled) && (
          // Next to the zoom buttons at the bottom left; on a narrow canvas the legend wraps.
          <Panel position="bottom-right" style={{ maxWidth: "calc(100% - 150px)" }}>
            {legend ? (
              <Legend history={!!run?.history} derived={links.derived} onHide={() => showLegend(false)} />
            ) : (
              // Hidden with ×: a small button brings it back (Nachtrag E23d2).
              <button
                type="button"
                title="Show the legend of the links"
                onClick={() => showLegend(true)}
                className="inline-flex h-5.5 cursor-pointer items-center rounded-sm border border-border bg-card px-2 text-2xs text-muted-foreground shadow-sm hover:text-foreground"
              >
                Legend
              </button>
            )}
          </Panel>
        )}
        {ghost && (
          <ViewportPortal>
            <Ghost {...ghost} color={categoryColor[catalog.get(ghost.type)?.category ?? "general"] ?? categoryColor.general} id={newActionId(workflow, ghost.type)} />
          </ViewportPortal>
        )}
        {(preview || auto !== "none") && (
          // The hints at the top right, one below the other (mockups E5, S44).
          <Panel position="top-right" className="flex flex-col items-end gap-1.5">
            {preview && (
              <span
                data-testid="preview-hint"
                className="inline-flex h-6.5 items-center gap-1.5 rounded-full border border-border bg-card px-2.5 text-xs text-foreground shadow-sm"
              >
                <EyeIcon width={14} height={14} />
                Preview up to <b>{preview.upTo}</b> · first {preview.limit} records · nothing is written
                <button
                  type="button"
                  title="End the preview"
                  aria-label="End the preview"
                  onClick={preview.onClose}
                  className="cursor-pointer border-0 bg-transparent p-0 text-muted-foreground hover:text-foreground"
                >
                  ×
                </button>
              </span>
            )}
            {auto !== "none" && (
              <span
                data-testid="auto-layout"
                className="inline-flex h-6.5 items-center gap-1.5 rounded-full border border-border bg-card px-2.5 text-xs text-muted-foreground shadow-sm"
              >
                <LayoutIcon width={14} height={14} />
                {auto === "all"
                  ? "Arranged automatically – the file has no layout yet"
                  : `Some ${pipeline ? "transforms" : "actions"} have no position and were arranged automatically`}
              </span>
            )}
          </Panel>
        )}
      </ReactFlow>
      {card && cardOutcome && cardLink && run && (
        <LinkCard
          outcome={cardOutcome}
          when={cardLink.when}
          sourceType={workflow.actions?.find((a) => a.id === cardLink.from)?.type ?? ""}
          derived={!!links?.derived}
          runId={run.id}
          joinTimeout={workflow.actions?.find((a) => a.id === cardLink.to)?.joinTimeout}
          style={card.style}
          onClose={() => setCard(null)}
          onShowData={onShowData}
          onOpenExpression={props.onOpenExpression && (() => props.onOpenExpression!(card.index))}
        />
      )}
      {context && (
        <ContextMenu
          {...context}
          pipeline={pipeline}
          definition={context.ids.length === 1 ? definitionOf(context.ids[0]) : null}
          canPaste={!!canPaste}
          onClose={() => setContext(null)}
          onClipboard={(op) => onClipboard?.(op, context.ids)}
          onExtract={props.onExtract && !pipeline ? () => props.onExtract!(context.ids) : undefined}
          onPaste={() => onPaste?.(context.at)}
          onDelete={() => onDelete?.(context.ids, [])}
        />
      )}
    </div>
  );
}

/** Context menu of the selected actions or of the free canvas (mockup E16, state "copy"). */
function ContextMenu(props: {
  x: number;
  y: number;
  ids: string[];
  pipeline: boolean;
  /** The file of the selected step if it is a composite action: "Open definition" (mockup E44a). */
  definition: string | null;
  canPaste: boolean;
  onClose: () => void;
  onClipboard: (op: "copy" | "cut") => void;
  /** "Save as building block…" (mockup E45, state "select"). */
  onExtract?: () => void;
  onPaste: () => void;
  onDelete: () => void;
}) {
  const { ids, pipeline } = props;
  const noun = pipeline ? "transform" : "action";
  const item = (label: string, key: string, icon: ReactNode, run: () => void, disabled = false, danger = false) => (
    <button
      type="button"
      role="menuitem"
      disabled={disabled}
      onClick={() => {
        props.onClose();
        run();
      }}
      className={
        "flex h-7.5 w-full cursor-pointer items-center gap-2.5 rounded-sm border-0 bg-transparent px-2 text-left hover:bg-muted disabled:cursor-default disabled:opacity-55 disabled:hover:bg-transparent " +
        (danger ? "text-destructive" : "")
      }
    >
      <span className={danger ? "" : "text-muted-foreground"}>{icon}</span>
      {label}
      <span className="ml-auto font-mono text-[10px] text-muted-foreground">{key}</span>
    </button>
  );
  return (
    <div
      role="menu"
      aria-label={ids.length > 0 ? `${ids.length} ${noun}${ids.length === 1 ? "" : "s"}` : "Canvas"}
      className="absolute z-10 w-49 rounded-lg border border-border bg-popover p-1 text-sm text-popover-foreground shadow-md"
      style={{ left: props.x, top: props.y }}
      onContextMenu={(e) => e.preventDefault()}
    >
      {props.definition && (
        <>
          {item("Open definition", keyHint("openDefinition"), <CompositeIcon width={15} height={15} />, () => openFile(props.definition!))}
          <hr className="mx-0 my-1 border-0 border-t border-border" />
        </>
      )}
      {ids.length > 0 && props.onExtract && (
        <>
          {item("Save as building block…", "", <CompositeIcon width={15} height={15} />, props.onExtract)}
          <hr className="mx-0 my-1 border-0 border-t border-border" />
        </>
      )}
      {ids.length > 0 && item("Cut", keyHint("clipboard", undefined, 1), <CutIcon width={15} height={15} />, () => props.onClipboard("cut"))}
      {ids.length > 0 && item("Copy", keyHint("clipboard"), <CopyIcon width={15} height={15} />, () => props.onClipboard("copy"))}
      {item("Paste", keyHint("clipboard", undefined, 2), <PasteIcon width={15} height={15} />, props.onPaste, !props.canPaste)}
      {ids.length > 0 && (
        <>
          <hr className="mx-0 my-1 border-0 border-t border-border" />
          {item("Delete", "Del", <TrashIcon width={15} height={15} />, props.onDelete, false, true)}
        </>
      )}
    </div>
  );
}

interface GhostState {
  type: string;
  x: number;
  y: number;
  /** The link the step goes into (mockup E22). */
  link?: string;
  hint?: { text: string; note?: string; blocked?: boolean };
}

/**
 * Preview of an action dropped from the palette: a dashed card on the 8-px grid; over a
 * link with a hint below it (mockup E22).
 */
function Ghost(props: GhostState & { id: string; color?: string }) {
  const { hint } = props;
  return (
    <>
      {hint && (
        <div
          data-testid="drop-hint"
          className="pointer-events-none absolute max-w-80 rounded-md border border-border bg-popover px-3 py-2 text-xs text-popover-foreground shadow-md"
          style={{ transform: `translate(${props.x}px, ${props.y + 64}px)`, borderColor: hint.blocked ? undefined : "var(--ring)" }}
        >
          <span className="flex items-center gap-1.5 font-medium">
            <span aria-hidden className={hint.blocked ? "text-muted-foreground" : "text-primary"}>
              {hint.blocked ? "ⓘ" : "⊕"}
            </span>
            {hint.text}
          </span>
          {hint.note && <span className="mt-0.5 block text-muted-foreground">{hint.note}</span>}
        </div>
      )}
    <div
      data-testid="drop-preview"
      className="pointer-events-none absolute flex h-13 w-44 items-center gap-2.5 rounded-lg border border-dashed border-node-selected bg-node pr-3 pl-2.5 opacity-70 shadow-md"
      style={{ transform: `translate(${props.x}px, ${props.y}px)` }}
    >
      <span className="grid size-7 shrink-0 place-items-center rounded-md" style={{ background: props.color, color: "var(--rn-tiefe-0)" }}>
        <ActionIcon type={props.type} known />
      </span>
      <span className="min-w-0 leading-tight">
        <span className="block truncate font-semibold">{props.id}</span>
        <span className="block truncate font-mono text-2xs text-muted-foreground">{props.type}</span>
      </span>
    </div>
    </>
  );
}

/** Dashed preview of a new link while it is drawn; new links are "On success". */
function ConnectionLine({ fromX, fromY, toX, toY }: ConnectionLineComponentProps) {
  return (
    <path
      d={linkPath(fromX, fromY, toX, toY).path}
      fill="none"
      stroke="var(--link-success)"
      strokeWidth={2}
      strokeDasharray="6 4"
    />
  );
}

/** Preview of a new pipeline link: a data link (grey). */
function DataConnectionLine({ fromX, fromY, toX, toY }: ConnectionLineComponentProps) {
  return <path d={linkPath(fromX, fromY, toX, toY).path} fill="none" stroke="var(--link-always)" strokeWidth={2} strokeDasharray="6 4" />;
}

/** Zoom buttons and zoom level, bottom left. */
function Controls() {
  const { zoomIn, zoomOut, fitView } = useReactFlow();
  const { zoom } = useViewport();
  const button =
    "grid size-7.5 cursor-pointer place-items-center border-0 border-b border-border bg-transparent text-muted-foreground last:border-b-0 hover:bg-muted hover:text-foreground";
  return (
    <Panel position="bottom-left" className="flex items-end gap-2">
      <div className="flex flex-col overflow-hidden rounded-md border border-border bg-card shadow-sm">
        <button type="button" title="Zoom in" aria-label="Zoom in" className={button} onClick={() => zoomIn()}>
          <PlusIcon width={14} height={14} />
        </button>
        <button type="button" title="Zoom out" aria-label="Zoom out" className={button} onClick={() => zoomOut()}>
          <MinusIcon width={14} height={14} />
        </button>
        <button
          type="button"
          title="Fit to view"
          aria-label="Fit to view"
          className={button}
          onClick={() => fitView({ padding: 0.15, maxZoom: 1 })}
        >
          <FitIcon width={14} height={14} />
        </button>
      </div>
      <span
        data-testid="zoom"
        className="inline-flex h-5.5 items-center rounded-sm border border-border bg-card px-2 font-mono text-2xs text-muted-foreground"
      >
        {Math.round(zoom * 100)} %
      </span>
    </Panel>
  );
}
