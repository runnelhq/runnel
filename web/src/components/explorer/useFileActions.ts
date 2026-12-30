import { useEffect, useRef, useState, type MouseEvent as ReactMouseEvent } from "react";
import {
  blockKindOf,
  blockName,
  blockNameProblem,
  createFile,
  createFolder,
  deleteFile,
  deleteFolder,
  fetchReferences,
  newKinds,
  projectFile,
  projectTemplate,
  renamePath,
  suffixOf,
  template,
  type Entry,
  type NewKind,
  type Reference,
} from "../../files";
import { reload } from "../../load";
import type { CreatedTemplate } from "../../templates";
import type { ExplorerChanges } from "../Explorer";
import { parentOf, type Editing, type Folders, type Menu, type Moving } from "./tree";

/**
 * Creating, renaming, moving and deleting files and folders in the explorer (mockups E11, E12),
 * with the menu, the name typed in the tree and the dialogs they open.
 */
export function useFileActions(p: {
  /** "New from template…", "New workflow" or "New pipeline" of an empty project (E32c2); seq changes with every request. */
  create?: { what: "template" | "workflow" | "pipeline"; seq: number } | null;
  changes?: ExplorerChanges;
  folders: Folders;
  all: Entry[];
}) {
  const { create, changes, folders, all } = p;
  const [menu, setMenu] = useState<Menu | null>(null);
  const [editing, setEditing] = useState<Editing | null>(null);
  // The name typed for a new file, kept when its row moves (see NameRow).
  const typed = useRef<string | null>(null);
  // The row that gets the focus after its name was typed (Node.tsx).
  const refocus = useRef<string | null>(null);
  const escape = () => {
    refocus.current = !editing ? null : "rename" in editing ? editing.rename.path : editing.dir;
    setEditing(null);
  };
  const [deleting, setDeleting] = useState<{ entry: Entry; refs: Reference[] | null } | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [moveTo, setMoveTo] = useState<Entry | null>(null);
  const [moving, setMoving] = useState<Moving | null>(null);
  // The folder a new connection or trigger is created in, while its dialog is open.
  const [newConnection, setNewConnection] = useState<string | null>(null);
  const [newTrigger, setNewTrigger] = useState<string | null>(null);
  // The dialog "New from template" (E32c1) is open.
  const [fromTemplate, setFromTemplate] = useState(false);
  const createRequest = create;
  useEffect(() => {
    if (!createRequest) return;
    if (createRequest.what === "template") setFromTemplate(true);
    else startCreateRef.current(createRequest.what);
  }, [createRequest]);
  const exists = (path: string) => all.some((e) => e.path.toLowerCase() === path.toLowerCase());
  /** Another building block of the same kind with the name of path (names are unique per kind, ADR 0032). */
  const sameName = (path: string, except?: string) => {
    const kind = blockKindOf(path);
    const name = blockName(path);
    return kind ? all.find((e) => e.type === "file" && e.path !== except && blockKindOf(e.path) === kind && blockName(e.path) === name)?.path : undefined;
  };
  const startCreate = (create: NewKind | "connection", dir?: string) => {
    setMenu(null);
    if (create === "trigger") return setNewTrigger(dir ?? newKinds.trigger.folder);
    if (create === "connection") return setNewConnection(dir ?? "connections");
    typed.current = null;
    setEditing({ create, dir: dir ?? newKinds[create].folder });
  };
  const startCreateRef = useRef(startCreate);
  startCreateRef.current = startCreate;
  const submit = async (name: string): Promise<string | null> => {
    if (!editing || !changes) return null;
    try {
      if ("create" in editing) {
        const kind = newKinds[editing.create];
        const path = (editing.dir ? editing.dir + "/" : "") + name + kind.suffix;
        if (blockKindOf(path)) {
          const problem = blockNameProblem(name);
          if (problem) return problem;
        }
        if (exists(path)) return `${path} already exists`;
        const other = sameName(path);
        if (other) return `A ${blockKindOf(path)} named ${name} already exists: ${other}`;
        if (editing.create === "folder") await createFolder(path);
        else await createFile(path, template(editing.create, name));
        setEditing(null);
        // the new entry is visible: its folder and the folders above it open
        for (let d = editing.dir; d; d = parentOf(d)) folders.setOpen(d, true);
        reload("tree");
        if (editing.create !== "folder") changes.onCreated(path);
        return null;
      }
      const from = editing.rename.path;
      const dir = from.includes("/") ? from.slice(0, from.lastIndexOf("/") + 1) : "";
      const to = dir + name + (editing.rename.type === "file" ? suffixOf(from) : "");
      if (to === from) {
        refocus.current = from;
        setEditing(null);
        return null;
      }
      // A file without a fixed ending gets one by its new name, e.g. dev.yaml → dev.environment.yaml
      // in a project from before ADR 0032: the name of the block is checked without it.
      if (blockKindOf(to)) {
        const problem = blockNameProblem(blockName(to));
        if (problem) return problem;
      }
      if (exists(to) && to.toLowerCase() !== from.toLowerCase()) return `${to} already exists`;
      const other = sameName(to, from);
      if (other) return `A ${blockKindOf(to)} named ${blockName(to)} already exists: ${other}`;
      refocus.current = from;
      setEditing(null);
      void startMove(from, to, true);
      return null;
    } catch (err) {
      return err instanceof Error ? err.message : String(err);
    }
  };
  const hasUnsaved = (entry: Entry) => {
    const dirty = entry.type === "file" ? changes?.isDirty(entry.path) : all.some((e) => e.path.startsWith(entry.path + "/") && changes?.isDirty(e.path));
    if (dirty) setProblem(`Save or close ${entry.name} first: it has unsaved changes`);
    return !!dirty;
  };
  const startRename = (entry: Entry) => {
    setMenu(null);
    if (entry.path === projectFile) return setProblem(`${projectFile} cannot be renamed: the project needs it`);
    if (!hasUnsaved(entry)) setEditing({ rename: entry });
  };
  /** A template was created (E32c1): its folders open, the main file opens, project.yaml is read again. */
  const createdTemplate = (created: CreatedTemplate) => {
    const res = created.result;
    setFromTemplate(false);
    for (const f of res.files) for (let d = parentOf(f); d; d = parentOf(d)) folders.setOpen(d, true);
    reload("tree");
    if (res.variables.length > 0) changes?.onChanged([projectFile]);
    if (res.main) changes?.onCreated(res.main);
    changes?.onTemplate?.(created);
  };
  /** Creates project.yaml again, named after the project folder (template in files.ts). */
  const createProject = async () => {
    setMenu(null);
    if (!changes) return;
    try {
      await createFile(projectFile, projectTemplate(changes.projectDir));
      reload("tree");
      changes.onCreated(projectFile);
    } catch (err) {
      setProblem(err instanceof Error ? err.message : String(err));
    }
  };
  const startMoveTo = (entry: Entry) => {
    setMenu(null);
    if (!hasUnsaved(entry)) setMoveTo(entry);
  };
  /**
   * Renames or moves from to to. Other files refer to building blocks by name (ADR 0032):
   * if the name changes and other files refer to it, the dialog "Update the references?"
   * asks first; files with unsaved changes are not changed (mockup E12). Moving to another
   * folder keeps the name and changes no references.
   */
  const startMove = async (from: string, to: string, rename: boolean) => {
    if (!changes) return;
    let refs: Reference[] = [];
    const named = blockKindOf(from) !== null && (blockKindOf(to) !== blockKindOf(from) || blockName(to) !== blockName(from));
    if (named) {
      try {
        refs = await fetchReferences(from);
      } catch {
        // Without the list the rename goes ahead; the check reports unknown names.
      }
    }
    if (refs.length === 0) return move(from, to, []);
    const chosen = new Set(refs.flatMap((r, i) => (changes.isDirty(r.file) ? [] : [i])));
    setMoving({ from, to, refs, chosen, rename });
  };
  const move = async (from: string, to: string, refs: Reference[]) => {
    if (!changes) return;
    setMoving(null);
    try {
      const res = await renamePath(from, to, refs.map((r) => ({ file: r.file, line: r.line })));
      // the moved entry stays visible: the folders it moved into open
      for (let d = parentOf(to); d; d = parentOf(d)) folders.setOpen(d, true);
      refocus.current = to;
      reload("tree");
      changes.onRenamed(from, to);
      if (res.updated.length > 0) changes.onChanged(res.updated);
      if (res.notUpdated.length > 0) {
        const first = res.notUpdated[0];
        setProblem(
          `${res.notUpdated.length === 1 ? "1 reference was" : `${res.notUpdated.length} references were`} not updated: ${first.file} (line ${first.line}): ${first.reason}`,
        );
      }
    } catch (err) {
      setProblem(err instanceof Error ? err.message : String(err));
    }
  };
  const startDelete = (entry: Entry) => {
    setMenu(null);
    setDeleting({ entry, refs: entry.type === "file" && (entry.kind === "workflow" || entry.kind === "pipeline") ? null : [] });
    if (entry.type === "file" && (entry.kind === "workflow" || entry.kind === "pipeline")) {
      fetchReferences(entry.path).then(
        (refs) => setDeleting((d) => (d?.entry === entry ? { entry, refs } : d)),
        () => setDeleting((d) => (d?.entry === entry ? { entry, refs: [] } : d)),
      );
    }
  };
  const confirmDelete = async () => {
    if (!deleting || !changes) return;
    const { entry } = deleting;
    try {
      if (entry.type === "dir") await deleteFolder(entry.path);
      else await deleteFile(entry.path);
      setDeleting(null);
      reload("tree");
      changes.onDeleted(entry.path);
    } catch (err) {
      setDeleting(null);
      setProblem(err instanceof Error ? err.message : String(err));
    }
  };
  const openMenu = (e: ReactMouseEvent, entry: Entry | null) => {
    if (!changes) return;
    e.preventDefault();
    e.stopPropagation();
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    setMenu({ x: e.type === "contextmenu" ? e.clientX : r.left, y: e.type === "contextmenu" ? e.clientY : r.bottom + 4, entry });
  };

  return { refocus, escape, menu, setMenu, openMenu, editing, setEditing, typed, deleting, setDeleting, problem, setProblem, moveTo, setMoveTo, moving, setMoving, newConnection, setNewConnection, newTrigger, setNewTrigger, fromTemplate, setFromTemplate, exists, sameName, startCreate, submit, hasUnsaved, startRename, createdTemplate, createProject, startMoveTo, startMove, move, startDelete, confirmDelete };
}
