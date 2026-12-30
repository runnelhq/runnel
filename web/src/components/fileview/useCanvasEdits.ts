import { useCallback, useRef, useState, type RefObject } from "react";
import {
  clipKind,
  copySteps,
  editWorkflow,
  fieldsList,
  graphOf,
  pasteSteps,
  splitLink,
  splitNote,
  validate,
  type CompositeAction,
  type EntryEdit,
  type GraphKind,
  type KeyValue,
  type Link,
  type Pasted,
  type Workflow,
  type WorkflowEdit,
} from "../../workflow";
import { listItems } from "../../yaml";
import { outputEdit, type ExecutorOutput } from "../../mapping";
import type { Selection } from "../Canvas";
import type { SettableKind } from "../LinkKinds";
import type { FieldValue, LinkChange } from "../properties/types";
import { count, type Doc, type Positions, type Setter, type Toast } from "./types";

/** The text copied last in this window (E16), to tell how many links were left out when it is pasted. */
let lastCopy: { text: string; omitted: number } | null = null;

/** "a", "a and b" or "a, b and c". */
const listed = (parts: string[]) => (parts.length < 2 ? parts.join("") : `${parts.slice(0, -1).join(", ")} and ${parts.at(-1)}`);

/** The links left out of text from the clipboard if it is the copy made last; the clipboard of Windows turns \n into \r\n. */
const omittedLinks = (text: string) =>
  lastCopy !== null && lastCopy.text.replace(/\r\n/g, "\n") === text.replace(/\r\n/g, "\n") ? lastCopy.omitted : 0;

/**
 * The changes of a workflow or pipeline on the canvas and in the properties panel (E6a, E6b, E7, E14, E16, E22):
 * each is applied to the text by the server as one undo step; deleting, cutting and pasting report in a toast.
 */
export function useCanvasEdits(opts: {
  path: string;
  graph: Workflow | undefined;
  graphKind: GraphKind | null;
  /** The head of a composite action (E44b2b1): its fields under with: and its outputs are its entries. */
  head?: CompositeAction;
  docRef: RefObject<Doc | null>;
  pending: RefObject<Promise<unknown> | null>;
  runEdit: (change: (text: string) => Promise<string>, field?: string, onError?: (message: string) => void) => Promise<string | null>;
  setToast: Setter<Toast | null>;
  setSelection: Setter<Selection>;
}) {
  const { path, graph, graphKind, head, docRef, pending, runEdit, setToast, setSelection } = opts;
  const steps = graphKind === "pipeline" ? "transforms" : "actions";
  const [renaming, setRenaming] = useState<string | null>(null);
  // Changes when something was copied, so that the context menu offers Paste.
  const [copies, setCopies] = useState(0);
  // Position of the mouse on the canvas, where Ctrl+V pastes.
  const pointer = useRef<{ x: number; y: number } | null>(null);

  const applyEdit = useCallback(
    (edit: WorkflowEdit, field?: string) => runEdit((text) => editWorkflow(path, text, edit, graphKind ?? "workflow"), field),
    [runEdit, path, graphKind],
  );

  const onDelete = useCallback(
    async (ids: string[], links: number[], notes: number[]) => {
      const before = graph?.links?.length ?? 0;
      const next = await applyEdit({ delete: ids, deleteLinks: links, ...(notes.length > 0 ? { notes: notes.map((index) => ({ op: "delete" as const, index })) } : {}) });
      if (next === null) return;
      const after = graphOf(await validate(path, next).catch(() => null));
      const removed = after ? before - (after.links?.length ?? 0) : links.length;
      const what = [];
      if (ids.length > 0) what.push(ids.length === 1 ? ids[0] : `${ids.length} ${steps}`);
      if (removed > 0 || ids.length + notes.length === 0) what.push(count(removed, "link"));
      if (notes.length > 0) what.push(count(notes.length, "note"));
      setToast({ text: `Deleted ${listed(what)}`, undo: true });
    },
    [applyEdit, graph, path, steps, setToast],
  );
  // A new action from the palette; its id can be changed right away (mockup E6b).
  const onAdd = useCallback(
    async (action: { id: string; type: string }, positions: Positions) => {
      if ((await applyEdit({ add: [action], move: positions })) !== null) setRenaming(action.id);
    },
    [applyEdit],
  );
  const onRename = useCallback((from: string, to: string) => void applyEdit({ rename: { [from]: to } }), [applyEdit]);
  // A step between the two ends of a link (mockup E22): one edit, so one step to undo.
  const onInsert = useCallback(
    async (action: { id: string; type: string }, link: number, positions: Positions) => {
      const l = graph?.links?.[link];
      if (!graph || !l) return;
      if ((await applyEdit({ add: [action], move: positions, ...splitLink(graph, link, action.id) })) === null) return;
      setSelection({ actions: [action.id], links: [] });
      setToast({ text: `Inserted ${action.id} between ${l.from} and ${l.to}`, detail: splitNote(graph, l, action.id) ?? undefined, status: "ok", undo: true });
    },
    [applyEdit, graph, setSelection, setToast],
  );

  // Copy, cut and paste (mockup E16): the clipboard holds the YAML text of the steps.
  const copy = useCallback(
    async (ids: string[], cut: boolean, notes: number[]) => {
      if (ids.length + notes.length === 0) return;
      await pending.current?.catch(() => undefined);
      const current = docRef.current;
      if (!current) return;
      try {
        const clip = await copySteps(path, current.text, ids, notes);
        await navigator.clipboard.writeText(clip.text);
        lastCopy = { text: clip.text, omitted: clip.omitted };
        setCopies((n) => n + 1);
        if (!cut) return;
        if ((await applyEdit({ delete: ids, notes: notes.map((index) => ({ op: "delete", index })) })) === null) return;
        const links = clip.links + clip.omitted;
        const what = [];
        if (clip.steps > 0) what.push(count(clip.steps, steps.slice(0, -1)));
        if (links > 0) what.push(count(links, "link"));
        if (clip.notes) what.push(count(clip.notes, "note"));
        setToast({ text: `Cut ${listed(what)}`, undo: true });
      } catch (err) {
        setToast({ text: cut ? "Could not cut" : "Could not copy", detail: err instanceof Error ? err.message : String(err), status: "error" });
      }
    },
    [path, applyEdit, steps, docRef, pending, setToast],
  );
  const paste = useCallback(
    async (text: string, at: { x: number; y: number } | null) => {
      if (!graphKind) return;
      const kind = clipKind(text);
      if (kind === null) return setToast({ text: "The clipboard holds no actions or transforms", status: "error" });
      if (kind !== "notes" && kind !== graphKind) {
        const from = /^# Runnel: (\d+ \w+)(?:,| and) .* from (.+)$/m.exec(text);
        return setToast({
          text: `${kind === "workflow" ? "Actions" : "Transforms"} cannot be pasted into a ${head ? "composite action" : graphKind}`,
          detail: from ? `the clipboard holds ${from[1]} from ${from[2].split("/").pop()}` : undefined,
          status: "error",
        });
      }
      const result: { pasted?: Pasted } = {};
      const position = at ? { x: Math.round(at.x / 8) * 8, y: Math.round(at.y / 8) * 8 } : undefined;
      const next = await runEdit(
        async (current) => {
          const r = await pasteSteps(path, current, position ? { text, at: position } : { text }, graphKind);
          result.pasted = r.pasted;
          return r.content;
        },
        undefined,
        (message) => setToast({ text: "Could not paste", detail: message, status: "error" }),
      );
      const pasted = result.pasted;
      if (next === null || !pasted) return;
      // The pasted notes are the last ones of the file.
      const total = pasted.notes ? listItems(next, "notes").length : 0;
      setSelection({ actions: pasted.ids, links: [], notes: Array.from({ length: pasted.notes ?? 0 }, (_, i) => total - pasted.notes! + i) });
      const noun = graphKind === "pipeline" ? "transform" : "action";
      const renamed = Object.entries(pasted.renamed ?? {});
      const detail: string[] = [];
      if (renamed.length > 0) detail.push(`renamed ${renamed.map(([a]) => a).join(", ")} to ${renamed.map(([, b]) => b).join(", ")}`);
      const omitted = omittedLinks(text);
      if (omitted > 0) detail.push(`${count(omitted, "link")} to other ${noun}s left out`);
      if (pasted.references > 0) detail.push(`${count(pasted.references, graphKind === "pipeline" ? "target" : "expression")} updated`);
      const what = [];
      if (pasted.ids.length > 0) what.push(count(pasted.ids.length, noun));
      if (pasted.links > 0) what.push(count(pasted.links, "link"));
      if (pasted.notes) what.push(count(pasted.notes, "note"));
      setToast({
        text: `Pasted ${listed(what)}`,
        detail: detail.join(" · ") || undefined,
        status: "ok",
        undo: true,
      });
    },
    [graphKind, head, path, runEdit, setSelection, setToast],
  );
  const pasteFromMenu = useCallback(
    (at: { x: number; y: number } | null) =>
      void navigator.clipboard.readText().then(
        (text) => paste(text, at),
        () => setToast({ text: "This browser does not allow reading the clipboard", detail: "paste with Ctrl+V", status: "error" }),
      ),
    [paste, setToast],
  );
  const onConnect = useCallback((link: Link) => void applyEdit({ addLinks: [link] }), [applyEdit]);
  const onLinkChange = useCallback(
    (index: number, change: LinkChange) => void applyEdit({ updateLinks: [{ index, ...change }] }),
    [applyEdit],
  );
  const onSetWorkflow = useCallback(
    (field: string, value: FieldValue) => void applyEdit({ setWorkflow: [{ field, value }] }, `workflow:${field}`),
    [applyEdit],
  );
  const onSet = useCallback(
    (id: string, field: string, value: FieldValue) => void applyEdit({ set: [{ id, field, value }] }, `${id}:${field}`),
    [applyEdit],
  );
  const onSetMap = useCallback(
    (id: string, field: string, map: { key: string; value: string }[]) =>
      void applyEdit({ set: [{ id, field, value: null, ...(map.length > 0 ? { map } : {}) }] }, `${id}:${field}`),
    [applyEdit],
  );
  // Lists of the configuration (E14): one step per change of the list.
  const onSetList = useCallback(
    (id: string, field: string, list: KeyValue[][] | null) =>
      void applyEdit({ set: [{ id, field, value: null, ...(list && list.length > 0 ? { list } : {}) }] }, `${id}:${field}`),
    [applyEdit],
  );
  const onSetTexts = useCallback(
    (id: string, field: string, texts: string[] | null) =>
      void applyEdit({ set: [{ id, field, value: null, ...(texts && texts.length > 0 ? { texts } : {}) }] }, `${id}:${field}`),
    [applyEdit],
  );
  // "Detect fields" (S46): the selected fields replace "fields:" as one undo step.
  const onWriteFields = useCallback(
    async (id: string, fields: { name: string; from?: string; type: string; format?: string }[]) => {
      const list = fieldsList(fields);
      const next = await applyEdit({ set: [{ id, field: "with.fields", value: null, ...(list.length > 0 ? { list } : {}) }] });
      if (next !== null) setToast({ text: `Wrote ${fields.length} ${fields.length === 1 ? "field" : "fields"} to ${id}`, undo: true });
    },
    [applyEdit, setToast],
  );
  // Parameters and outputs (E7c): typing in one field of an entry is one undo step; a deleted entry can be restored.
  const onEntry = useCallback(
    async (e: EntryEdit) => {
      const names = head
        ? (e.list === "with" ? head.fieldNames : head.outputNames)
        : (e.list === "parameters" ? graph?.parameters : graph?.outputs)?.map((x) => x.name);
      const name = e.op === "delete" ? names?.[e.index ?? 0] : undefined;
      const key = e.op === "set" ? `${e.list}:${e.index}:${e.field}` : undefined;
      const next = await applyEdit({ entries: [e] }, key);
      const noun = e.list === "parameters" ? "parameter" : e.list === "with" ? "field" : "output";
      if (next !== null && e.op === "delete") setToast({ text: `Deleted ${noun} ${name ?? ""}`.trim(), undo: true });
    },
    [applyEdit, graph, head, setToast],
  );
  // The output of an executor on a link (mockup S56b, state exlink): rows of the executor, and the link a data link.
  const onLinkOutput = useCallback(
    (index: number, output: ExecutorOutput) => {
      const edit = graph ? outputEdit(graph, index, output) : null;
      if (edit) void applyEdit(edit);
    },
    [applyEdit, graph],
  );
  const onLinkKind = useCallback(
    (index: number, kind: SettableKind) =>
      void applyEdit({ updateLinks: [kind === "data" || kind === "error" || kind === "info" ? { index, type: kind } : { index, when: kind }] }),
    [applyEdit],
  );

  return {
    renaming,
    setRenaming,
    pointer,
    canPaste: copies >= 0 && lastCopy !== null,
    applyEdit,
    onDelete,
    onAdd,
    onRename,
    onInsert,
    copy,
    paste,
    pasteFromMenu,
    onConnect,
    onLinkChange,
    onSetWorkflow,
    onSet,
    onSetMap,
    onSetList,
    onSetTexts,
    onWriteFields,
    onEntry,
    onLinkKind,
    onLinkOutput,
  };
}
