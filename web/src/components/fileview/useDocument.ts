import { useEffect, useMemo, useState } from "react";
import { fetchFile, saveFile } from "../../files";
import { useReloads } from "../../load";
import { validate, type Validation } from "../../workflow";
import { createWaiting } from "../properties/types";
import { checkWithRetries, createDocument, docOf, emptyView, isDirty } from "./document";
import type { FileHandle } from "./types";

/**
 * The text of a file (E6a, E9) for its view; what happens to it is in document.ts. Loads it at the start
 * and again after a reconnect – unless there are unsaved changes, which are kept.
 */
export function useDocument(
  path: string,
  onDirty: (path: string, dirty: boolean) => void,
  onRegister: (path: string, handle: FileHandle | null) => void,
) {
  const [view, setView] = useState(emptyView);
  const { file, waiting } = useMemo(() => {
    const waiting = createWaiting();
    return { file: createDocument(path, { fetchFile, saveFile, applyWaiting: waiting.apply }, setView), waiting };
  }, [path]);
  const doc = docOf(view);
  const dirty = isDirty(view);

  const server = useReloads("server");
  useEffect(() => {
    if (isDirty(file.view())) return;
    return file.load();
  }, [file, server]);

  useEffect(() => onDirty(path, dirty), [path, dirty, onDirty]);

  useEffect(() => {
    onRegister(path, file.handle);
    return () => onRegister(path, null);
  }, [path, file, onRegister]);

  return {
    state: view.state,
    doc,
    dirty,
    docRef: file.docRef,
    /** The fields of this file that still wait for the pause, for WaitingInputs. */
    waiting,
    load: file.load,
    setText: file.setText,
    runEdit: file.runEdit,
    pending: file.pending,
    settle: file.settle,
    canUndo: view.undo.length > 0,
    canRedo: view.redo.length > 0,
    doUndo: file.undo,
    doRedo: file.redo,
    save: file.save,
    conflict: view.conflict,
    setConflict: file.setConflict,
    editError: view.editError,
    setEditError: file.setEditError,
    typing: view.typing,
    onPending: file.onPending,
    flushTyping: file.flushTyping,
  };
}

/**
 * The server checks the text shown and returns the parsed workflow or pipeline for the canvas;
 * again when the catalog changes (a plugin trusted or untrusted). A check that fails keeps the
 * last result, so that the canvas stays, and is tried again a few times (with longer pauses).
 */
export function useValidation(enabled: boolean, path: string, text: string | undefined, catalogVersion: number) {
  const [result, setResult] = useState<{ path: string; validation: Validation } | null>(null);
  const [checking, setChecking] = useState(false);
  useEffect(() => {
    if (!enabled || text === undefined) return;
    setChecking(true);
    return checkWithRetries(
      () => validate(path, text),
      (validation) => {
        if (validation) setResult({ path, validation });
        setChecking(false);
      },
    );
  }, [enabled, path, text, catalogVersion]);
  return { validation: result?.path === path ? result.validation : null, checking };
}
