import { useCallback, useEffect, useRef, useState, type RefObject } from "react";
import { useHelpRequests, type HelpRequest } from "../../help";
import type { GraphKind, Workflow } from "../../workflow";
import type { Selection } from "../Canvas";
import type { HelpTarget } from "../HelpPanel";
import type { View } from "./types";

/**
 * Keyboard shortcuts of the active tab: Ctrl+S, Ctrl+Z, Ctrl+Y / Ctrl+Shift+Z, F5 (run), Ctrl+. (cancel),
 * Ctrl+C / Ctrl+X on the canvas; Ctrl+V on the canvas pastes at the mouse (E16).
 */
export function useShortcuts(opts: {
  active: boolean;
  isGraph: boolean;
  editsText: boolean;
  /** Copy, cut and paste work on an editable canvas (E16). */
  canvasEdit: boolean;
  selection: Selection;
  pointer: RefObject<{ x: number; y: number } | null>;
  save: () => Promise<boolean>;
  doUndo: () => void;
  doRedo: () => void;
  requestRun: (dialog: boolean) => void;
  cancelRun: () => Promise<void> | void;
  copy: (ids: string[], cut: boolean) => Promise<void>;
  paste: (text: string, at: { x: number; y: number } | null) => Promise<void>;
}) {
  const { active, isGraph, editsText, canvasEdit, selection, pointer, save, doUndo, doRedo, requestRun, cancelRun, copy, paste } = opts;
  useEffect(() => {
    if (!active || !editsText) return;
    const onKey = (e: KeyboardEvent) => {
      if (isGraph && e.key === "F5" && !e.ctrlKey && !e.metaKey && !e.altKey) {
        e.preventDefault(); // instead of reloading the page
        requestRun(e.shiftKey);
        return;
      }
      if (!(e.ctrlKey || e.metaKey) || e.altKey) return;
      if (isGraph && e.key === ".") {
        e.preventDefault();
        void cancelRun();
        return;
      }
      const k = e.key.toLowerCase();
      // In a text field (id, search), undo and redo belong to the field.
      const t = e.target as HTMLElement | null;
      if (k !== "s" && t && (t.isContentEditable || ["INPUT", "TEXTAREA"].includes(t.tagName))) return;
      if (k === "s") {
        e.preventDefault();
        void save();
      } else if (k === "z" && !e.shiftKey) {
        e.preventDefault();
        doUndo();
      } else if (k === "y" || (k === "z" && e.shiftKey)) {
        e.preventDefault();
        doRedo();
      } else if ((k === "c" || k === "x") && canvasEdit && selection.actions.length > 0 && !window.getSelection()?.toString()) {
        e.preventDefault();
        void copy(selection.actions, k === "x");
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [active, isGraph, editsText, save, doUndo, doRedo, requestRun, cancelRun, canvasEdit, selection, copy]);

  // Ctrl+V on the canvas pastes at the mouse (E16); in text fields it pastes text as usual.
  useEffect(() => {
    if (!active || !canvasEdit) return;
    const onPaste = (e: ClipboardEvent) => {
      const t = e.target as HTMLElement | null;
      if (t && (t.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(t.tagName))) return;
      e.preventDefault();
      void paste(e.clipboardData?.getData("text/plain") ?? "", pointer.current);
    };
    document.addEventListener("paste", onPaste);
    return () => document.removeEventListener("paste", onPaste);
  }, [active, canvasEdit, paste, pointer]);
}

/**
 * The help of a building block (mockup E15c), shown in place of the properties panel: requests of the
 * palette, and F1 for the selected step or in the form of a connection. Opened from the palette, there is
 * only × (decision for mockup E15c); from the field connection of a step, "‹ Properties" goes back (mockup E15f).
 */
export function useHelp(opts: {
  active: boolean;
  enabled: boolean;
  graphKind: GraphKind | null;
  selection: Selection;
  graph: Workflow | undefined;
  panel: boolean;
  view: View;
  /** The type of a connection file, for F1 in its form (mockup E15f). */
  connectionType: string;
}) {
  const { active, enabled, graphKind, selection, graph, panel, view, connectionType } = opts;
  const [help, setHelp] = useState<HelpTarget | null>(null);
  const onHelpRequest = useCallback((r: HelpRequest) => setHelp({ type: r.type, kind: r.kind, back: r.back }), []);
  useHelpRequests(active && enabled, onHelpRequest);
  // The handler reads the latest state through a ref: re-registering it after each render
  // left a gap in which F1 right after selecting a step still saw the old selection.
  const f1State = useRef({ graphKind, selection, graph, panel, view, connectionType });
  f1State.current = { graphKind, selection, graph, panel, view, connectionType };
  useEffect(() => {
    if (!active) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "F1" || e.defaultPrevented) return;
      const s = f1State.current;
      if (s.connectionType && s.view === "canvas") {
        e.preventDefault();
        setHelp({ type: s.connectionType, kind: "connection", back: false });
        return;
      }
      if (!s.graphKind) return;
      e.preventDefault(); // instead of the help of the browser
      const one = s.selection.actions.length === 1 ? s.graph?.actions?.find((a) => a.id === s.selection.actions[0]) : undefined;
      if (one) setHelp({ type: one.type, kind: s.graphKind, back: s.panel && s.view === "canvas", step: one.id });
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [active]);
  return { help, setHelp };
}
