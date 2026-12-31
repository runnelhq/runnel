import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { Note, NoteEdit, NoteFields, Workflow, WorkflowEdit } from "../../workflow";
import type { Selection } from "../Canvas";
import type { Positions, Setter } from "./types";

/** A new note that is not in the file yet: it gets there with its first text. */
interface NewNote {
  /** Its place in the list: after the notes of the file. */
  index: number;
  note: Note;
  /** The edit that adds it is on its way. */
  sent: boolean;
}

/** The fields of a note after a change; null removes one. */
export function withFields(note: Note, fields: NoteFields): Note {
  const next = { ...note, ...fields } as Record<string, unknown>;
  for (const k of Object.keys(next)) if (next[k] === null) delete next[k];
  return next as unknown as Note;
}

/**
 * The notes on the canvas (mockup E41). A new note is shown at once but written only with its first text: left
 * empty, it disappears without a trace in the file and in the undo history.
 */
export function useNotes(opts: {
  /** The workflow or pipeline of the file. */
  file: Workflow | undefined;
  selection: Selection;
  setSelection: Setter<Selection>;
  applyEdit: (edit: WorkflowEdit, field?: string) => Promise<string | null>;
  onDelete: (ids: string[], links: number[], notes: number[]) => Promise<void>;
  copy: (ids: string[], cut: boolean, notes: number[]) => Promise<void>;
  /** Shows the properties with the cursor in the text. */
  showText: () => void;
}) {
  const { file, selection, setSelection, applyEdit, onDelete, copy, showText } = opts;
  const inFile = file?.notes?.length ?? 0;
  const [added, setAdded] = useState<NewNote | null>(null);
  // The latest state for changes that arrive before the next render, e.g. when a field is left.
  const latest = useRef<NewNote | null>(null);
  const update = useCallback((next: NewNote | null) => {
    latest.current = next;
    setAdded(next);
  }, []);
  // Where the next note goes, added while the edit of this one is still on its way: only then is its number known.
  const following = useRef<{ x: number; y: number } | null>(null);
  const shown = added?.index === inFile ? added : null;
  const graph = useMemo(() => (file && shown ? { ...file, notes: [...(file.notes ?? []), shown.note] } : file), [file, shown]);

  const start = useCallback(
    (at: { x: number; y: number }) => {
      update({ index: inFile, note: { ...at, text: "" }, sent: false });
      setSelection({ actions: [], links: [], notes: [inFile] });
      showText();
    },
    [inFile, setSelection, showText, update],
  );

  // Written (the file has it now), or left without a text.
  const selected = !!added && !!selection.notes?.includes(added.index);
  useEffect(() => {
    const a = latest.current;
    if (!a || (a.index === inFile && (selected || a.sent))) return;
    const next = following.current;
    following.current = null;
    if (next) start(next);
    else update(null);
  }, [added, inFile, selected, start, update]);

  const isNew = useCallback((index: number) => latest.current !== null && latest.current.index === index && !latest.current.sent, []);

  const addNote = useCallback(
    (at: { x: number; y: number }) => {
      if (!file) return;
      if (latest.current?.sent && latest.current.index === inFile) following.current = at;
      else start(at);
    },
    [file, inFile, start],
  );
  const setNote = useCallback(
    async (index: number, fields: NoteFields) => {
      const a = latest.current;
      if (!a || !isNew(index)) return void applyEdit({ notes: [{ op: "set", index, fields }] }, `note:${index}:${Object.keys(fields).join()}`);
      const note = withFields(a.note, fields);
      if (note.text.trim() === "") return update({ ...a, note });
      update({ ...a, note, sent: true });
      if ((await applyEdit({ notes: [{ op: "add", fields: { ...note } }] })) !== null || latest.current?.index !== index) return;
      following.current = null;
      update({ ...latest.current, sent: false });
    },
    [applyEdit, isNew, update],
  );
  /** Moves steps and notes together, as one step to undo. */
  const move = useCallback(
    (positions: Positions, notes: { index: number; x: number; y: number }[]) => {
      const edits: NoteEdit[] = [];
      for (const { index, x, y } of notes) {
        if (isNew(index)) void setNote(index, { x, y });
        else edits.push({ op: "set", index, fields: { x, y } });
      }
      const steps = Object.keys(positions).length > 0;
      if (steps || edits.length > 0) void applyEdit({ ...(steps ? { move: positions } : {}), ...(edits.length > 0 ? { notes: edits } : {}) });
    },
    [applyEdit, isNew, setNote],
  );
  const remove = useCallback(
    async (ids: string[], links: number[], notes: number[]) => {
      const rest = notes.filter((n) => !isNew(n));
      if (rest.length < notes.length) update(null);
      // The numbers of the notes after a deleted one change.
      if (notes.length > 0) setSelection({ actions: [], links: [] });
      if (ids.length + links.length + rest.length > 0) await onDelete(ids, links, rest);
    },
    [isNew, onDelete, setSelection, update],
  );
  const copyWithNotes = useCallback(
    async (ids: string[], cut: boolean, notes: number[]) => {
      const rest = notes.filter((n) => !isNew(n));
      if (cut && rest.length > 0) setSelection({ actions: [], links: [] });
      await copy(ids, cut, rest);
    },
    [copy, isNew, setSelection],
  );
  return { graph, addNote, setNote, move, remove, copy: copyWithNotes };
}
