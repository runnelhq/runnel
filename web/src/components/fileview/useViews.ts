import { useCallback, useEffect, useRef, useState } from "react";
import { problemTarget, type GraphKind, type Problem, type Workflow } from "../../workflow";
import { listItems, type Item } from "../../yaml";
import type { Selection } from "../Canvas";
import type { Doc, Setter, View } from "./types";

/**
 * The shown view of a file (canvas or YAML, E9) and the ways between them: a line shown in the YAML view,
 * switching that keeps the element in sight, and a click on a problem.
 */
export function useViews(opts: {
  initial: View;
  doc: Doc | null;
  graph: Workflow | undefined;
  graphKind: GraphKind | null;
  selection: Selection;
  setSelection: Setter<Selection>;
  /** Shows (true) or hides the properties. */
  setPanel: (show: boolean) => void;
  setFocusField: Setter<{ key: string; seq: number; expand?: boolean } | null>;
}) {
  const { doc, graph, graphKind, selection, setSelection, setPanel, setFocusField } = opts;
  const [view, setView] = useState<View>(opts.initial);
  const [focusLine, setFocusLine] = useState<number | null>(null);
  // The line to show in the YAML editor.
  const [yamlFocus, setYamlFocus] = useState<{ line: number; seq: number; from?: number; to?: number } | null>(null);
  const [cursor, setCursor] = useState<string | null>(null);
  // The line of the cursor in the YAML view: switching to the canvas selects what is there.
  const cursorLine = useRef<number | null>(null);
  // The canvas reports an empty selection while it goes away; only the shown canvas selects.
  const viewRef = useRef(view);
  viewRef.current = view;
  // Leaving the YAML view forgets its cursor; entering it, the editor reports where it is
  // (this effect runs after the editor's own, so it must not reset then).
  useEffect(() => {
    if (view !== "yaml") setCursor(null);
  }, [view]);

  const showInYAML = useCallback((line: number, from?: number, to?: number) => {
    setView("yaml");
    setFocusLine(line);
    setYamlFocus((f) => ({ line, seq: (f?.seq ?? 0) + 1, from, to }));
  }, []);
  const stepInYAML = (id: string) => {
    const item = listItems(doc?.text ?? "", graphKind === "pipeline" ? "transforms" : "actions").find((i) => i.id === id);
    if (item) showInYAML(item.from);
  };

  // Switching keeps the element (focus fix): the YAML view opens at the selected step or
  // link, the canvas selects the step or link the cursor of the YAML view is in.
  const switchView = useCallback(
    (next: View) => {
      if (next === view) return;
      const text = doc?.text ?? "";
      const steps = graphKind === "pipeline" ? "transforms" : "actions";
      if (next === "yaml") {
        cursorLine.current = null;
        const note = selection.notes?.length === 1 && selection.actions.length + selection.links.length === 0 ? selection.notes[0] : null;
        const action = !selection.notes?.length && selection.actions.length === 1 && selection.links.length === 0 ? selection.actions[0] : null;
        const link = !selection.notes?.length && selection.links.length === 1 && selection.actions.length === 0 ? selection.links[0] : null;
        const item = action ? listItems(text, steps).find((i) => i.id === action) : link !== null ? listItems(text, "links")[link] : note !== null ? listItems(text, "notes")[note] : undefined;
        if (item) return showInYAML(item.from);
        setView("yaml");
        return;
      }
      const line = cursorLine.current;
      setView(next);
      if (line === null || !graph) return;
      const at = (items: Item[]) => items.findIndex((i) => line >= i.from && line <= i.to);
      const step = listItems(text, steps)[at(listItems(text, steps))];
      const linkIndex = at(listItems(text, "links"));
      if (step?.id && graph.actions?.some((a) => a.id === step.id)) setSelection({ actions: [step.id], links: [] });
      else if (linkIndex >= 0 && graph.links && linkIndex < graph.links.length) setSelection({ actions: [], links: [linkIndex] });
      else {
        const note = at(listItems(text, "notes"));
        if (note >= 0 && note < (graph.notes?.length ?? 0)) setSelection({ actions: [], links: [], notes: [note] });
      }
    },
    [view, doc, graphKind, selection, graph, showInYAML, setSelection],
  );

  // A click on a problem selects what it belongs to and shows the field in the properties panel.
  const openProblem = useCallback(
    (p: Problem) => {
      // In the YAML view a problem shows its line (E9).
      if (view === "yaml") {
        if (p.line) showInYAML(p.line);
        return;
      }
      const target = graph ? problemTarget(graph, p) : null;
      if (!target) {
        if (p.line) showInYAML(p.line);
        return;
      }
      setSelection({ actions: target.action ? [target.action] : [], links: target.link !== undefined ? [target.link] : [], ...(target.note !== undefined ? { notes: [target.note] } : {}) });
      setPanel(true);
      if (target.field) setFocusField((f) => ({ key: target.field!, seq: (f?.seq ?? 0) + 1 }));
    },
    [graph, view, showInYAML, setSelection, setPanel, setFocusField],
  );

  return { view, viewRef, focusLine, yamlFocus, cursor, setCursor, cursorLine, showInYAML, stepInYAML, switchView, openProblem };
}
