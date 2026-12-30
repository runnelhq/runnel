import { useEdgesState, useNodesState } from "@xyflow/react";
import { useCallback, useEffect, useRef, type Dispatch, type RefObject, type SetStateAction } from "react";
import type { CanvasNode, Selection } from "../Canvas";
import type { LinkEdgeType } from "../LinkEdge";
import { nodeIds, sameSet, splitNodes } from "./graph";

/**
 * The nodes and links of React Flow with their selection: they follow the workflow and keep the selection, take the
 * selection of the file view (e.g. after renaming in the properties panel) and report changes with onSelect.
 */
export function useSelection(
  computed: CanvasNode[],
  computedEdges: LinkEdgeType[],
  renaming: string | null | undefined,
  selection: Selection | undefined,
  onSelect: ((s: Selection) => void) | undefined,
  setMenu: Dispatch<SetStateAction<string | null>>,
  /** The selected nodes (steps and notes), starting with those of the file view (e.g. when switching back from the YAML view). */
  selectedRef: RefObject<Set<string>>,
) {
  const selectedLinksRef = useRef(new Set<string>((selection?.links ?? []).map(String)));
  // Local node and edge state for dragging and selection; it follows the workflow and keeps the selection.
  // The nodes start with the current selection, so that React Flow does not report an empty one first.
  const [nodes, setNodes, onNodesChange] = useNodesState<CanvasNode>(computed.map((n) => ({ ...n, selected: selectedRef.current.has(n.id) })));
  const [edges, setEdges, onEdgesChange] = useEdgesState<LinkEdgeType>(computedEdges.map((e) => ({ ...e, selected: selectedLinksRef.current.has(e.id) })));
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
  }, [computed, renaming, setNodes, selectedRef]);
  useEffect(() => {
    if (!selection) return;
    const links = selection.links.map(String);
    if (!sameSet(selectedLinksRef.current, links) && links.every((id) => computedEdges.some((e) => e.id === id))) {
      selectedLinksRef.current = new Set(links);
      setEdges((es) => es.map((e) => ({ ...e, selected: selectedLinksRef.current.has(e.id) })));
    }
    // A renamed action is selected once the workflow with its new id has arrived.
    const wanted = nodeIds(selection);
    if (sameSet(selectedRef.current, wanted) || !wanted.every((id) => computed.some((n) => n.id === id))) return;
    selectedRef.current = new Set(wanted);
    setNodes((ns) => ns.map((n) => ({ ...n, selected: selectedRef.current.has(n.id) })));
  }, [selection, computed, computedEdges, setNodes, setEdges, selectedRef]);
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
  }, [computedEdges, setEdges, setMenu]);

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
      if (!same) onSelect?.({ ...splitNodes(ids), links: links.map(Number) });
    },
    [onSelect, selectedRef],
  );
  /** Selects exactly these nodes and links, e.g. on a right click or when the card of a link opens. */
  const selectOnly = useCallback(
    (nodes: string[], links: number[]) => {
      const ids = links.map(String);
      selectedRef.current = new Set(nodes);
      selectedLinksRef.current = new Set(ids);
      setNodes((ns) => ns.map((n) => ({ ...n, selected: nodes.includes(n.id) })));
      setEdges((es) => es.map((e) => ({ ...e, selected: ids.includes(e.id) })));
      onSelect?.({ ...splitNodes(nodes), links });
    },
    [onSelect, setNodes, setEdges, selectedRef],
  );
  return { nodes, edges, setEdges, onNodesChange, onEdgesChange, onSelectionChange, selectOnly };
}
