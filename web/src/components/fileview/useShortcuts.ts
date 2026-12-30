import { useCallback, useEffect, useRef, useState, type RefObject } from "react";
import { useHelpRequests, type HelpRequest } from "../../help";
import { matches } from "../../shortcuts";
import { compositeFile, isComposite } from "../../catalog";
import { openFile } from "../../reference";
import { projectFilesNow } from "../../files";
import { mappedFile, openMapped } from "../../mapping";
import type { GraphKind, Workflow } from "../../workflow";
import type { Selection } from "../Canvas";
import type { HelpTarget } from "../HelpPanel";
import type { View } from "./types";
import { modalOpen } from "../returnFocus";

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
  /** F5 of a test file (runs the test, E46b) or a trigger (starts its target, E48). */
  runFile?: () => void;
  cancelRun: () => Promise<void> | void;
  copy: (ids: string[], cut: boolean, notes: number[]) => Promise<void>;
  paste: (text: string, at: { x: number; y: number } | null) => Promise<void>;
}) {
  const { active, isGraph, editsText, canvasEdit, selection, pointer, save, doUndo, doRedo, requestRun, runFile, cancelRun, copy, paste } = opts;
  useEffect(() => {
    if (!active || !editsText) return;
    const onKey = (e: KeyboardEvent) => {
      if (modalOpen()) {
        // The browser must not reload or save the page either.
        if (matches(e, "run") || matches(e, "runDialog") || matches(e, "save")) e.preventDefault();
        return;
      }
      // Holding F5 starts one run, not one after the other.
      if (e.repeat && (matches(e, "run") || matches(e, "runDialog"))) return e.preventDefault();
      if (isGraph && (matches(e, "run") || matches(e, "runDialog"))) {
        e.preventDefault(); // instead of reloading the page
        requestRun(e.shiftKey);
        return;
      }
      if (runFile && matches(e, "run")) {
        e.preventDefault();
        runFile();
        return;
      }
      if (isGraph && matches(e, "cancelRun")) {
        e.preventDefault();
        void cancelRun();
        return;
      }
      if (matches(e, "save")) {
        e.preventDefault();
        void save();
        return;
      }
      // In a text field (id, search), undo and redo belong to the field.
      const t = e.target as HTMLElement | null;
      if (t && (t.isContentEditable || ["INPUT", "TEXTAREA"].includes(t.tagName))) return;
      if (matches(e, "undo")) {
        e.preventDefault();
        doUndo();
      } else if (matches(e, "redo")) {
        e.preventDefault();
        doRedo();
      } else if (matches(e, "clipboard") && canvasEdit && selection.actions.length + (selection.notes?.length ?? 0) > 0 && !window.getSelection()?.toString()) {
        e.preventDefault();
        void copy(selection.actions, e.key.toLowerCase() === "x", selection.notes ?? []);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [active, isGraph, editsText, save, doUndo, doRedo, requestRun, runFile, cancelRun, canvasEdit, selection, copy]);

  // Ctrl+V on the canvas pastes at the mouse (E16); in text fields it pastes text as usual.
  useEffect(() => {
    if (!active || !canvasEdit) return;
    const onPaste = (e: ClipboardEvent) => {
      if (modalOpen()) return;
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
 * palette, and F1 for the selected step or in the form of a connection.
 * F12 opens the definition of a selected composite action (mockup E44a). Opened from the palette, there is
 * only × (decision for mockup E15c); from the field connection of a step, "‹ Properties" goes back (mockup E15f).
 */
export function useHelp(opts: {
  /** The file: F12 on a mapping opens its pipeline with where it came from (mockup S56b, state open). */
  path: string;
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
  const { path, active, enabled, graphKind, selection, graph, panel, view, connectionType } = opts;
  const [help, setHelp] = useState<HelpTarget | null>(null);
  const onHelpRequest = useCallback((r: HelpRequest) => setHelp({ type: r.type, kind: r.kind, back: r.back }), []);
  useHelpRequests(active && enabled, onHelpRequest);
  // The handler reads the latest state through a ref: re-registering it after each render
  // left a gap in which F1 right after selecting a step still saw the old selection.
  const f1State = useRef({ path, graphKind, selection, graph, panel, view, connectionType });
  f1State.current = { path, graphKind, selection, graph, panel, view, connectionType };
  useEffect(() => {
    if (!active) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented) return;
      if (modalOpen()) {
        if (matches(e, "help")) e.preventDefault(); // instead of the help of the browser
        return;
      }
      const s = f1State.current;
      // F12 on a selected composite action opens the file that defines it (mockup E44a), on a mapping its pipeline (S56b).
      if (matches(e, "openDefinition")) {
        const one = s.view === "canvas" && s.selection.actions.length === 1 ? s.graph?.actions?.find((a) => a.id === s.selection.actions[0]) : undefined;
        const file =
          s.graphKind === "pipeline" ? mappedFile(one, projectFilesNow()) : s.graphKind === "workflow" && one && isComposite(one.type) ? compositeFile(one.type) : null;
        if (file) {
          e.preventDefault();
          if (s.graphKind === "pipeline") openMapped(file, { path: s.path, action: one!.id });
          else openFile(file);
        }
        return;
      }
      if (!matches(e, "help")) return;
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
