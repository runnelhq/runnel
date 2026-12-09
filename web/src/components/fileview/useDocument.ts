import { useCallback, useEffect, useRef, useState } from "react";
import { APIError, fetchFile, saveFile } from "../../files";
import { validate, type Validation } from "../../workflow";
import { applyWaiting } from "../properties/types";
import type { Doc, FileHandle, History, State } from "./types";

const historyLimit = 100;

/**
 * The text of a file (E6a, E9): loading it (again after a reconnect, keeping unsaved changes), the changes with
 * undo and redo, the edits on their way to the server one after the other, and saving with the ETag – a 412
 * means the file was changed elsewhere (conflict).
 */
export function useDocument(
  path: string,
  epoch: number,
  onDirty: (path: string, dirty: boolean) => void,
  onRegister: (path: string, handle: FileHandle | null) => void,
) {
  const [state, setState] = useState<State>({ status: "loading" });
  const [undo, setUndo] = useState<string[]>([]);
  const [redo, setRedo] = useState<string[]>([]);
  const [conflict, setConflict] = useState(false);
  const [editError, setEditError] = useState<string | null>(null);
  // Editing in the YAML view (E9): typed text waiting for the typing pause, and the function
  // that hands over typed text at once.
  const [typing, setTyping] = useState(false);
  // Typed text the YAML editor has not handed over yet (typing pause): a reload must keep it.
  const typingRef = useRef(false);
  const onPending = useCallback((pending: boolean) => {
    typingRef.current = pending;
    setTyping(pending);
  }, []);
  const flushTyping = useRef<(() => void) | null>(null);

  const doc = state.status === "loaded" ? state.doc : null;
  const dirty = doc !== null && doc.text !== doc.saved;

  const dirtyRef = useRef(false);
  dirtyRef.current = dirty;
  const docRef = useRef<Doc | null>(null);
  docRef.current = doc;

  const load = useCallback((force = false) => {
    let cancelled = false;
    fetchFile(path).then(
      (f) => {
        // A reload must never replace changes made while it was on its way: neither text
        // typed but not handed over yet, nor text handed over but not rendered yet (the
        // reload after connecting could otherwise undo the last typing before a save).
        if (cancelled) return;
        const pendingChanges = () => typingRef.current || (docRef.current !== null && docRef.current.text !== docRef.current.saved);
        if (!force && (dirtyRef.current || pendingChanges())) return;
        // Also checked against the state itself: an update queued before this one wins.
        setState((s) =>
          !force && s.status === "loaded" && s.doc.text !== s.doc.saved
            ? s
            : { status: "loaded", doc: { text: f.text, saved: f.text, etag: f.etag ?? "*", encoding: f.encoding } },
        );
        setUndo([]);
        setRedo([]);
      },
      (err: unknown) =>
        !cancelled &&
        setState({
          status: "error",
          code: err instanceof APIError ? err.status : undefined,
          message: err instanceof Error ? err.message : String(err),
        }),
    );
    return () => {
      cancelled = true;
    };
  }, [path]);

  // Load at start and after a reconnect – unless there are unsaved changes, which are kept.
  useEffect(() => {
    if (dirtyRef.current) return;
    return load();
  }, [load, epoch]);

  useEffect(() => onDirty(path, dirty), [path, dirty, onDirty]);

  // Key of the field changed last: further changes of it are one undo step (decision for mockup E7).
  const lastField = useRef<string | null>(null);
  const setText = useCallback((next: string, history: History) => {
    const current = docRef.current;
    if (!current || current.text === next) return;
    const prev = current.text;
    if (history !== "merge") lastField.current = null;
    if (history === "merge") {
      setRedo([]);
    } else if (history === "push") {
      setUndo((u) => [...u.slice(-historyLimit + 1), prev]);
      setRedo([]);
    } else if (history === "undo") {
      setUndo((u) => u.slice(0, -1));
      setRedo((r) => [...r, prev]);
    } else {
      setRedo((r) => r.slice(0, -1));
      setUndo((u) => [...u, prev]);
    }
    docRef.current = { ...current, text: next }; // visible to a save right away, before the next render
    setState((s) => (s.status === "loaded" ? { status: "loaded", doc: { ...s.doc, text: next } } : s));
  }, []);

  // The edits on their way to the server, one after the other; saving waits for them.
  const pending = useRef<Promise<unknown> | null>(null);
  const runEdit = useCallback(
    (change: (text: string) => Promise<string>, field?: string, onError?: (message: string) => void): Promise<string | null> => {
      const run = async () => {
        await pending.current?.catch(() => undefined);
        const current = docRef.current;
        if (!current) return null;
        try {
          const next = await change(current.text);
          const merge = field !== undefined && lastField.current === field;
          setText(next, merge ? "merge" : "push");
          lastField.current = field ?? null;
          setEditError(null);
          return next;
        } catch (err) {
          const message = err instanceof Error ? err.message : String(err);
          if (onError) onError(message);
          else setEditError(message);
          return null;
        }
      };
      const request = run();
      pending.current = request;
      return request;
    },
    [setText],
  );

  const doUndo = useCallback(() => {
    if (undo.length > 0) setText(undo[undo.length - 1], "undo");
  }, [undo, setText]);
  const doRedo = useCallback(() => {
    if (redo.length > 0) setText(redo[redo.length - 1], "redo");
  }, [redo, setText]);

  // Saving: with the ETag of the loaded text; a 412 means the file was changed elsewhere.
  const save = useCallback(
    async (overwrite = false): Promise<boolean> => {
      flushTyping.current?.();
      // Fields of the canvas and the forms still waiting for the pause, then all edits on their way (#556).
      applyWaiting();
      await pending.current?.catch(() => undefined);
      const current = docRef.current;
      if (!current) return false;
      if (current.text === current.saved && !overwrite) return true;
      try {
        const etag = await saveFile(path, current.text, overwrite ? "*" : current.etag, current.encoding);
        setState((s) => (s.status === "loaded" ? { status: "loaded", doc: { ...s.doc, saved: current.text, etag } } : s));
        setConflict(false);
        return true;
      } catch (err) {
        if (err instanceof APIError && err.status === 412) setConflict(true);
        else setEditError(`Could not save: ${err instanceof Error ? err.message : String(err)}`);
        return false;
      }
    },
    [path],
  );

  useEffect(() => {
    onRegister(path, { save: () => save() });
    return () => onRegister(path, null);
  }, [path, save, onRegister]);

  return {
    state,
    doc,
    dirty,
    docRef,
    load,
    setText,
    runEdit,
    pending,
    canUndo: undo.length > 0,
    canRedo: redo.length > 0,
    doUndo,
    doRedo,
    save,
    conflict,
    setConflict,
    editError,
    setEditError,
    typing,
    onPending,
    flushTyping,
  };
}

/** How often a check that failed (the server not reachable, a file being written) is tried again, and the pause before the first try. */
const validateRetries = 3;
const validateRetryDelay = 500;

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
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const check = (attempt: number) => {
      validate(path, text).then(
        (validation) => {
          if (cancelled) return;
          setResult({ path, validation });
          setChecking(false);
        },
        () => {
          if (cancelled) return;
          if (attempt < validateRetries) timer = setTimeout(() => check(attempt + 1), validateRetryDelay * 2 ** attempt);
          else setChecking(false);
        },
      );
    };
    setChecking(true);
    check(0);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [enabled, path, text, catalogVersion]);
  return { validation: result?.path === path ? result.validation : null, checking };
}
