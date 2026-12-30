import { type FileContent } from "../../files";
import type { Doc, FileHandle, History, State } from "./types";
import { APIError } from "../../request";

/** Undo keeps this many steps. */
export const historyLimit = 100;

/** What the document needs from outside: the server and the fields of the open views. */
export interface DocumentIO {
  fetchFile: (path: string) => Promise<FileContent>;
  saveFile: (path: string, text: string, etag: string, encoding: string) => Promise<string>;
  /** Applies the inputs of fields that still wait for the pause (#556). */
  applyWaiting: () => void;
}

/** What the view shows of the document; every change gives a new object. */
export interface DocumentView {
  state: State;
  /** Changes of fields the server did not get: the fields still show them, so they count as unsaved. */
  hasFailed: boolean;
  undo: string[];
  redo: string[];
  /** The file was changed elsewhere since it was loaded (412). */
  conflict: boolean;
  editError: string | null;
  /** Typed text the YAML editor has not handed over yet (typing pause). */
  typing: boolean;
}

export const emptyView: DocumentView = { state: { status: "loading" }, hasFailed: false, undo: [], redo: [], conflict: false, editError: null, typing: false };

export const docOf = (v: DocumentView): Doc | null => (v.state.status === "loaded" ? v.state.doc : null);

/** Whether the document has changes that are not saved. */
export function isDirty(v: DocumentView): boolean {
  const doc = docOf(v);
  return doc !== null && (doc.text !== doc.saved || v.hasFailed);
}

/** A change of a field that did not reach the server; done again before the next change and before saving. */
interface FailedEdit {
  key: string;
  change: (text: string) => Promise<string>;
}

/** Whether the server did not get to answer a request: no connection, or an error of its own. Else it rejected the change. */
const unreachable = (err: unknown) => !(err instanceof APIError) || err.status >= 500;

const messageOf = (err: unknown) => (err instanceof Error ? err.message : String(err));

export type FileDocument = ReturnType<typeof createDocument>;

/**
 * The text of a file (E6a, E9) without React, see useDocument: loading it (keeping unsaved changes),
 * the changes with undo and redo, the edits on their way to the server one after the other, and saving
 * with the ETag – a 412 means the file was changed elsewhere (conflict). onChange gets every new view.
 */
export function createDocument(path: string, io: DocumentIO, onChange: (v: DocumentView) => void) {
  let view = emptyView;
  const set = (change: Partial<DocumentView>) => {
    const keys = Object.keys(change) as (keyof DocumentView)[];
    if (keys.every((k) => view[k] === change[k])) return;
    view = { ...view, ...change };
    onChange(view);
  };
  const doc = () => docOf(view);
  const setDoc = (change: Partial<Doc>) => {
    const current = doc();
    if (current) set({ state: { status: "loaded", doc: { ...current, ...change } } });
  };

  // Hands over typed text at once; set by the YAML editor (E9).
  const flushTyping: { current: (() => void) | null } = { current: null };
  // The edits on their way to the server, one after the other; saving waits for them.
  const pending: { current: Promise<unknown> | null } = { current: null };
  // How many of them there are: a reload must not replace the text they work on.
  let editing = 0;
  let saving: Promise<boolean> | null = null;
  // Changes of fields the server did not get, in their order. A newer change of the same field replaces its old one.
  let failed: FailedEdit[] = [];
  const keepFailed = (edits: FailedEdit[]) => {
    failed = edits;
    set({ hasFailed: edits.length > 0 });
  };
  // Key of the field changed last: further changes of it are one undo step (decision for mockup E7).
  let lastField: string | null = null;

  /**
   * Loads the file. Without force, an answer counts only if nothing was entered or saved since the
   * request: unsaved changes are kept, whatever the answer is. The result cancels the load.
   */
  const load = (force = false) => {
    let cancelled = false;
    const before = doc();
    const outdated = () => cancelled || (!force && (view.typing || editing > 0 || isDirty(view) || doc() !== before));
    io.fetchFile(path).then(
      (f) => {
        if (outdated()) return;
        failed = [];
        lastField = null; // the next change of the same field is an undo step of its own
        set({ state: { status: "loaded", doc: { text: f.text, saved: f.text, etag: f.etag ?? "*", encoding: f.encoding } }, hasFailed: false, undo: [], redo: [] });
      },
      (err: unknown) => {
        if (!outdated()) set({ state: { status: "error", code: err instanceof APIError ? err.status : undefined, message: messageOf(err) } });
      },
    );
    return () => {
      cancelled = true;
    };
  };

  const setText = (next: string, history: History) => {
    const current = doc();
    if (!current || current.text === next) return;
    const { undo, redo } = view;
    if (history !== "merge") lastField = null;
    const steps = {
      merge: { undo, redo: [] },
      push: { undo: [...undo.slice(-historyLimit + 1), current.text], redo: [] },
      undo: { undo: undo.slice(0, -1), redo: [...redo, current.text] },
      redo: { undo: [...undo, current.text], redo: redo.slice(0, -1) },
    };
    set({ ...steps[history], state: { status: "loaded", doc: { ...current, text: next } } });
  };

  /** Does the changes again that the server did not get; returns the message of the last one it rejected. */
  const applyFailed = async (superseded?: string): Promise<string | null> => {
    let rejected: string | null = null;
    for (let current = doc(); failed.length > 0 && current; current = doc()) {
      const [first, ...rest] = failed;
      if (first.key !== superseded) {
        try {
          setText(await first.change(current.text), "push");
        } catch (err) {
          if (unreachable(err)) throw err; // still no connection: all stay in their order
          rejected = messageOf(err);
        }
      }
      keepFailed(rest);
    }
    return rejected;
  };

  /**
   * Applies a change to the text. field: changes of the same field are one undo step. retryKey
   * (default: field) names a change that sets one field; it is kept if the server cannot be
   * reached, and done again before the next change and before saving.
   */
  const runEdit = (change: (text: string) => Promise<string>, field?: string, onError?: (message: string) => void, retryKey = field): Promise<string | null> => {
    const before = pending.current;
    const run = async () => {
      await before?.catch(() => undefined);
      if (!doc()) return null;
      try {
        const rejected = await applyFailed(retryKey);
        const next = await change(doc()!.text);
        setText(next, field !== undefined && lastField === field ? "merge" : "push");
        lastField = field ?? null;
        set({ editError: rejected });
        return next;
      } catch (err) {
        if (retryKey !== undefined && unreachable(err)) keepFailed([...failed.filter((f) => f.key !== retryKey), { key: retryKey, change }]);
        if (onError) onError(messageOf(err));
        else set({ editError: messageOf(err) });
        return null;
      }
    };
    editing++; // from here on, also while it waits for the one before
    const request = run().finally(() => void editing--);
    pending.current = request;
    return request;
  };

  /**
   * Text typed in the YAML view, fields still waiting for the pause (#556), changes the server did
   * not get, and all edits on their way: afterwards the document holds all the user entered; false:
   * some of it could not be applied.
   */
  const settle = async (): Promise<boolean> => {
    flushTyping.current?.();
    io.applyWaiting();
    await pending.current?.catch(() => undefined);
    if (failed.length > 0) await runEdit((text) => Promise.resolve(text));
    return failed.length === 0;
  };

  /** Saves with the ETag of the loaded text. One after the other: a second Ctrl+S needs the ETag the first one gets. */
  const save = (overwrite = false): Promise<boolean> => {
    const before = saving;
    const run = async () => {
      const settled = await settle();
      await before;
      const current = doc();
      if (!current || !settled) return false;
      if (current.text === current.saved && !overwrite) return true;
      try {
        const etag = await io.saveFile(path, current.text, overwrite ? "*" : current.etag, current.encoding);
        setDoc({ saved: current.text, etag });
        set({ conflict: false });
        return true;
      } catch (err) {
        if (err instanceof APIError && err.status === 412) set({ conflict: true });
        else set({ editError: `Could not save: ${messageOf(err)}` });
        return false;
      }
    };
    return (saving = run());
  };

  return {
    view: () => view,
    /** The document at this moment, also between two renders. */
    docRef: {
      get current() {
        return doc();
      },
    },
    flushTyping,
    pending,
    load,
    setText,
    runEdit,
    settle,
    save,
    handle: { save: () => save() } satisfies FileHandle,
    undo: () => {
      if (view.undo.length > 0) setText(view.undo[view.undo.length - 1], "undo");
    },
    redo: () => {
      if (view.redo.length > 0) setText(view.redo[view.redo.length - 1], "redo");
    },
    onPending: (typing: boolean) => set({ typing }),
    setConflict: (conflict: boolean) => set({ conflict }),
    setEditError: (e: string | null | ((now: string | null) => string | null)) => set({ editError: typeof e === "function" ? e(view.editError) : e }),
  };
}

/** How often a check that failed (the server not reachable, a file being written) is tried again, and the pause before the first try. */
export const checkRetries = 3;
export const checkRetryDelay = 500;

/**
 * Runs a check until it answers, a few times with longer pauses. onEnd gets the answer, or undefined
 * when it was given up. The result cancels it: an answer that comes later does not count.
 */
export function checkWithRetries<T>(check: () => Promise<T>, onEnd: (result: T | undefined) => void): () => void {
  let cancelled = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const attempt = (n: number) => {
    check().then(
      (result) => !cancelled && onEnd(result),
      () => {
        if (cancelled) return;
        if (n < checkRetries) timer = setTimeout(() => attempt(n + 1), checkRetryDelay * 2 ** n);
        else onEnd(undefined);
      },
    );
  };
  attempt(0);
  return () => {
    cancelled = true;
    clearTimeout(timer);
  };
}
