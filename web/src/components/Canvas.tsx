import { useCallback, useEffect, useEffectEvent, useMemo, useRef, useState, type MouseEvent as ReactMouseEvent, type RefObject } from "react";
import { Background, BackgroundVariant, ReactFlow, ReactFlowProvider, ViewportPortal, useReactFlow, type Connection, type EdgeTypes, type NodeTypes } from "@xyflow/react";
import { categoryColor, compositeFile, isComposite, useCatalog } from "../catalog";
import { openFile } from "../reference";
import { cannotInsert, newActionId, type Link, type NoteFields, type Problem, type Workflow } from "../workflow";
import type { RunView } from "../run";
import type { LinkResults } from "../links";
import type { StepSummary } from "../stepdata";
import { ActionNode, type ActionNodeType } from "./ActionNode";
import { NoteNode, type NoteNodeType } from "./NoteNode";
import { LinkEdge, type LinkEdgeType } from "./LinkEdge";
import type { SettableKind } from "./LinkKinds";
import { LinkCard } from "./LinkResults";
import { HintsPanel, LegendPanel } from "./canvas/CanvasPanels";
import { ContextMenu } from "./canvas/ContextMenu";
import { ConnectionLine, Controls, DataConnectionLine } from "./canvas/Controls";
import { Ghost } from "./canvas/Ghost";
import { buildGraph, canConnect, middleOfLink, newLink, nodeIds, snap, snapGrid, splitNodes, type Positions } from "./canvas/graph";
import { executorOutputs, pipelineKinds } from "./canvas/LinkMenu";
import { useKeepMiddle } from "./canvas/useKeepMiddle";
import { useLinkCard } from "./canvas/useLinkCard";
import { usePaletteDrop } from "./canvas/usePaletteDrop";
import { useAddNote, useNoteNodes } from "./canvas/useNoteNodes";
import { useMoveNodes } from "./canvas/useMoveNodes";
import { useSelection } from "./canvas/useSelection";
import { modalOpen } from "./returnFocus";
import { useProjectFiles } from "../files";
import { CanvasFile, mappedFile, openMapped, type ExecutorOutput } from "../mapping";

/** A step or a note (E41). */
export type CanvasNode = ActionNodeType | NoteNodeType;

const nodeTypes: NodeTypes = { action: ActionNode, note: NoteNode };
const edgeTypes: EdgeTypes = { link: LinkEdge };

// Stable key lists: React Flow re-registers its key handlers whenever these change.
const deleteKeys = ["Delete", "Backspace"];
const multiSelectionKeys = ["Control", "Meta"];

/** Selected actions (ids), links and notes (index in their list). */
export interface Selection {
  actions: string[];
  links: number[];
  notes?: number[];
}

export interface CanvasProps {
  workflow: Workflow;
  /** The file shown: a mapping opens its pipeline with where it came from (mockup S56b, state open). */
  path?: string;
  problems: Problem[];
  onShowInYAML: (line: number) => void;
  /** Called with the new positions after steps and notes were moved (of all steps if the file has no complete layout). */
  onMove?: (positions: Positions, notes: { index: number; x: number; y: number }[]) => void;
  /** Called with the ids of the actions and the indexes of the links and notes to delete (Delete key, menus). */
  onDelete?: (ids: string[], links: number[], notes: number[]) => void;
  /** Called with the position of a new note (menu of the canvas, button and key N; mockup E41). */
  onAddNote?: (at: { x: number; y: number }) => void;
  /** Called with the changed position and size of a note. */
  onSetNote?: (index: number, fields: NoteFields) => void;
  /** Shows the text of a note in the properties (double-click). */
  onEditNote?: () => void;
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
  /** Sets the output of an executor on a link (mockup S56b, state exlink). */
  onLinkOutput?: (index: number, output: ExecutorOutput) => void;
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
  /** Copy or cut the given actions and notes (context menu, E16). */
  onClipboard?: (op: "copy" | "cut", ids: string[], notes: number[]) => void;
  /** "Save as building block…" for the given actions and notes (context menu, E45); workflows only. */
  onExtract?: (selection: { ids: string[]; notes: number[] }) => void;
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
      <CanvasFile.Provider value={props.path ?? null}>
        <Graph {...props} />
      </CanvasFile.Provider>
    </ReactFlowProvider>
  );
}

function Graph(props: CanvasProps) {
  const { workflow, problems, onShowInYAML, onMove, onDelete, onAdd, onRename, onConnect, onLinkKind, onLinkOutput, renaming, onRenaming, onSelect, selection, problemsInPanel, run, preview } =
    props;
  const { onClipboard, onPaste, canPaste, pointer, onInsert, stepData, onShowData, links, defaultJoin } = props;
  const pipeline = workflow.kind === "pipeline";
  const catalog = useCatalog(workflow.kind);
  const editable = onMove !== undefined;
  const { screenToFlowPosition } = useReactFlow();
  const files = useProjectFiles();
  const [menu, setMenu] = useState<string | null>(null);
  const closeMenu = useCallback(() => setMenu(null), []);
  // Context menu of the selection or the free canvas (E16): position in the container and on the canvas.
  const [context, setContext] = useState<{ x: number; y: number; at: { x: number; y: number }; ids: string[] } | null>(null);
  const container = useRef<HTMLDivElement>(null);
  useKeepMiddle(container);
  // Starts with the selection of the file view, e.g. when switching back from the YAML view.
  const selectedRef = useRef(new Set<string>(nodeIds(selection)));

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
  const { steps, computedEdges, auto } = useMemo(
    () => {
      const { computed: steps, ...rest } = buildGraph({ workflow, problems, catalog, editable, onShowInYAML, problemsInPanel, run, preview, stepData, onShowData, links, defaultJoin, renaming, onRenaming, finishRename });
      return { steps, ...rest };
    },
    [workflow, problems, catalog, onShowInYAML, problemsInPanel, run, preview, editable, renaming, onRenaming, finishRename, stepData, onShowData, links, defaultJoin],
  );
  const { onAddNote } = props;
  const computed = useNoteNodes(workflow, steps, props.onSetNote);
  const { nodes, edges, setEdges, onNodesChange, onEdgesChange, onSelectionChange, selectOnly } = useSelection(computed, computedEdges, renaming, selection, onSelect, setMenu, selectedRef);

  const { withLayout, onNodeDragStop } = useMoveNodes(nodes, computed, auto, onMove);
  const { ghost, setGhost, onDragOver, onDrop } = usePaletteDrop({ workflow, catalog, nodes, edges, withLayout, onAdd, onInsert });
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

  /** The file that defines a step that is a composite action (mockup E44a), or the pipeline of a mapping (S56b), or null. */
  const definitionOf = (id: string) => {
    const action = workflow.actions?.find((a) => a.id === id);
    if (workflow.kind === "pipeline") return mappedFile(action, files);
    const type = action?.type;
    return type && isComposite(type) && catalog.has(type) ? compositeFile(type) : null;
  };
  const openDefinition = (id: string) => {
    const file = definitionOf(id);
    if (file && pipeline) openMapped(file, props.path ? { path: props.path, action: id } : null);
    else if (file) openFile(file);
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
      selectOnly(ids, []);
    }
    openContext(e, ids);
  };
  useEffect(() => {
    if (!context) return;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setContext(null);
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [context]);

  const chosen = splitNodes(context?.ids);

  const addNote = useAddNote(container, !!context || !!menu, onAddNote);

  const isValidConnection = useCallback((c: Connection | LinkEdgeType) => canConnect(workflow, c), [workflow]);
  const connect = useCallback(
    (c: Connection) => {
      // New pipeline links are data links, those dropped on the info port info links (mockup S23b);
      // their type is changed in the link menu.
      if (onConnect && c.source && c.target) onConnect(newLink(workflow, c));
    },
    [onConnect, workflow],
  );

  const { card, setCard, legend, showLegend, openCard } = useLinkCard(container, selectOnly, closeMenu);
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
      // In a pipeline, D, E and I choose the type of the link (mockups S25a and S23b, state "link"); R, W and O the
      // outputs results, rows and outputs of an executor (mockup S56b).
      const plain = pipeline && !e.ctrlKey && !e.metaKey && !e.altKey;
      const kind = plain && pipelineKinds.find(([, , key]) => key?.toLowerCase() === e.key.toLowerCase())?.[0];
      const edge = edges.find((x) => x.id === menu);
      const output = plain && edge?.data?.executor && executorOutputs(edge.data.executor).find(([, , key]) => key.toLowerCase() === e.key.toLowerCase())?.[0];
      if (output) {
        e.preventDefault();
        setMenu(null);
        return onLinkOutput?.(Number(menu), output);
      }
      // Info only for transforms that take lookup data (mockup S23b).
      if (!kind || (kind === "info" && !edge?.data?.infoTarget)) return;
      e.preventDefault();
      setMenu(null);
      if (edge && edge.data?.kind !== kind) onLinkKind?.(Number(menu), kind);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [menu, pipeline, edges, onLinkKind, onLinkOutput]);

  const shownEdges = useMemo(
    () =>
      edges.map((e) => ({
        ...e,
        data: {
          ...e.data!,
          menu: editable && menu === e.id,
          onOpenMenu: editable ? () => openMenu(e.id) : undefined,
          onCloseMenu: closeMenu,
          onKind: (when: SettableKind) => {
            setMenu(null);
            if (when !== e.data?.kind) onLinkKind?.(Number(e.id), when);
          },
          onOutput: (output: ExecutorOutput) => {
            setMenu(null);
            onLinkOutput?.(Number(e.id), output);
          },
          onDelete: () => {
            setMenu(null);
            onDelete?.([], [Number(e.id)], []);
          },
          onOutcome: () => openCard(Number(e.id)),
          cardOpen: card?.index === Number(e.id),
          dropTarget: ghost?.link === e.id,
          insertable: onInsert ? insertable : undefined,
          onInsert: (type: string) => insertInto(e.id, type),
        },
      })),
    [edges, editable, menu, openMenu, closeMenu, onLinkKind, onLinkOutput, onDelete, ghost?.link, onInsert, insertable, insertInto, openCard, card?.index],
  );

  return (
    <div
      ref={container}
      data-menu-bounds=""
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
        // Delete and Backspace in a dialog must not reach the selected steps behind it.
        onBeforeDelete={() => Promise.resolve(!modalOpen())}
        onDelete={({ nodes: ns, edges: es }) => {
          const { actions, notes } = splitNodes(ns.map((n) => n.id));
          const ids = new Set(actions);
          // Links of deleted actions are removed with them.
          const links = es.filter((e) => !ids.has(e.source) && !ids.has(e.target)).map((e) => Number(e.id));
          if (ids.size + links.length + notes.length > 0) onDelete?.(actions, links, notes);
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
          if (node.type === "note") props.onEditNote?.();
          else openDefinition(node.id);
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
        <Controls onAddNote={onAddNote && (() => addNote())} />
        {!pipeline && links && [...links.links.values()].some((o) => o.result && !o.disabled) && (
          <LegendPanel legend={legend} history={!!run?.history} derived={!!links.derived} onLegend={showLegend} />
        )}
        {ghost && (
          <ViewportPortal>
            <Ghost {...ghost} color={categoryColor[catalog.get(ghost.type)?.category ?? "general"] ?? categoryColor.general} id={newActionId(workflow, ghost.type)} />
          </ViewportPortal>
        )}
        {(preview || auto !== "none") && <HintsPanel preview={preview} auto={auto} pipeline={pipeline} />}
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
          x={context.x}
          y={context.y}
          ids={chosen.actions}
          notes={chosen.notes}
          onAddNote={onAddNote && (() => addNote(context.at))}
          pipeline={pipeline}
          definition={context.ids.length === 1 ? definitionOf(context.ids[0]) : null}
          onOpenDefinition={() => openDefinition(context.ids[0])}
          canPaste={!!canPaste}
          onClose={() => setContext(null)}
          onClipboard={(op) => onClipboard?.(op, chosen.actions, chosen.notes)}
          onExtract={props.onExtract && !pipeline ? () => props.onExtract!({ ids: chosen.actions, notes: chosen.notes }) : undefined}
          onPaste={() => onPaste?.(context.at)}
          onDelete={() => onDelete?.(chosen.actions, [], chosen.notes)}
        />
      )}
    </div>
  );
}
