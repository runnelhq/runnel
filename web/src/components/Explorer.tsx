import { useState, type KeyboardEvent } from "react";
import { newKinds, projectFile, type Entry } from "../files";
import type { CreatedTemplate } from "../templates";
import { runTests } from "../tests";
import { ContextMenu } from "./explorer/ContextMenu";
import { ExplorerDialogs } from "./explorer/ExplorerDialogs";
import { ExplorerHeader } from "./explorer/ExplorerHeader";
import { NameRow, Node } from "./explorer/Node";
import { treeKey, useFolders, visibleRows } from "./explorer/tree";
import { useDrag } from "./explorer/useDrag";
import { useFileActions } from "./explorer/useFileActions";
import { useTreeInfo } from "./explorer/useTreeInfo";
import { CloseButton } from "./CloseButton";

/** Changes of the project files made in the explorer, for the tabs (E11). */
export interface ExplorerChanges {
  onCreated: (path: string) => void;
  onRenamed: (from: string, to: string) => void;
  onDeleted: (path: string) => void;
  /** Files changed on the server (references updated, E12): open tabs load them again. */
  onChanged: (paths: string[]) => void;
  /** Whether a file has unsaved changes (it cannot be renamed then). */
  isDirty: (path: string) => boolean;
  /** A template was created (E32c2): the recipe and the message beside the canvas. */
  onTemplate?: (created: CreatedTemplate) => void;
  /** Absolute path of the project, for "Copy path". */
  projectDir: string | null;
}

/**
 * Project explorer: the project tree (mockup E4), folders of the top level open until
 * the user opens or closes them (kept per project, useFolders). Files and
 * folders are created, renamed and deleted here (mockup design/mockups/e11-files.html)
 * and moved by dragging or with "Move to…" (mockup design/mockups/e12-organize.html).
 * Renaming a building block offers to update the references of other files to its new
 * name; moving keeps the name and changes none (ADR 0032).
 */
export function Explorer(props: {
  tree: Entry | null;
  error: string | null;
  selected: string | null;
  onOpen: (path: string) => void;
  onReload: () => void;
  changes?: ExplorerChanges;
  /** Shows a file: opens its folders and scrolls its row into view ("Reveal in explorer", E21). */
  reveal?: { path: string; seq: number } | null;
  /** Signs beside files, e.g. ⚠ with the number of missing secrets at project.yaml (mockup S39f). */
  marks?: Map<string, { text: string; title: string }>;
  /** "New from template…", "New workflow" or "New pipeline" of an empty project (E32c2); seq changes with every request. */
  create?: { what: "template" | "workflow" | "pipeline"; seq: number } | null;
  /** Quick open and the search in the project (mockup E28): buttons in the header, pressed while open. */
  search?: { quickOpen: boolean; searchOpen: boolean; onQuickOpen: () => void; onSearch: () => void };
}) {
  const { changes } = props;
  const folders = useFolders(props.tree?.name);
  const { all, connectionTypes, connectionIcons, plugins, triggersOff } = useTreeInfo(props.tree);
  const actions = useFileActions({ create: props.create, onReload: props.onReload, changes, folders, all });
  const { menu, setMenu, openMenu, editing, setEditing, typed, problem, setProblem, exists, submit, startCreate, startRename } = actions;
  const { drag, dragHandlers } = useDrag({ changes, exists, hasUnsaved: actions.hasUnsaved, setProblem, startMove: actions.startMove });

  // Tab stops once at the tree (mockup E54): at the row last focused, else the open file, else the first.
  const [lastRow, setLastRow] = useState<string | null>(null);
  const rows = visibleRows(props.tree?.children ?? [], folders.isOpen);
  const shown = (path: string | null) => (rows.some((r) => r.entry.path === path) ? path : null);
  const tabStop = shown(lastRow) ?? shown(props.selected) ?? rows[0]?.entry.path ?? null;
  const rowOf = (target: EventTarget) => (target instanceof Element ? target.closest<HTMLElement>("[data-row]") : null);
  const onKeyDown = (e: KeyboardEvent<HTMLUListElement>) => {
    const path = rowOf(e.target)?.dataset.row;
    if (path === undefined || e.ctrlKey || e.altKey || e.metaKey || e.shiftKey) return;
    const move = treeKey(e.key, path, rows, folders.isOpen);
    if (!move) return;
    e.preventDefault();
    if (move === "stay") return;
    if ("open" in move) return folders.setOpen(path, move.open);
    e.currentTarget.querySelector<HTMLElement>(`[data-row="${CSS.escape(move.go)}"]`)?.focus();
  };

  const creatingAt = editing && "create" in editing ? editing.dir : null;
  const nameRow = editing && "create" in editing && (
    <NameRow
      key="new"
      kind={editing.create}
      initial={newKinds[editing.create].name}
      // The row moves into its folder when the tree arrives after "New"; what was typed stays.
      typed={typed.current}
      onType={(name) => (typed.current = name)}
      suffix={newKinds[editing.create].suffix}
      hint={(name) => {
        const path = (editing.dir ? editing.dir + "/" : "") + name + newKinds[editing.create].suffix;
        return editing.create === "folder" ? `Enter creates the folder ${path} · Esc cancels` : `Enter creates ${path} · Esc cancels`;
      }}
      depth={editing.dir ? editing.dir.split("/").length : 0}
      onSubmit={submit}
      onCancel={() => setEditing(null)}
      onEscape={actions.escape}
    />
  );
  const dirExists = creatingAt === "" || (creatingAt !== null && all.some((e) => e.type === "dir" && e.path === creatingAt));

  return (
    <section aria-label="Explorer" className="flex min-h-30 flex-[0_1_auto] flex-col">
      <ExplorerHeader
        search={props.search}
        onNew={changes ? (e) => openMenu(e, null) : undefined}
        onCollapse={() => folders.collapseAll((props.tree?.children ?? []).filter((e) => e.type === "dir").map((e) => e.path))}
        onReload={props.onReload}
      />
      {props.error && (
        <p role="alert" className="mx-2 mt-0 mb-1 flex gap-2 rounded-sm bg-danger-soft px-2 py-1 text-2xs text-status-failed">
          <span>✖</span>
          <span className="min-w-0 break-words">{props.error}</span>
        </p>
      )}
      {problem && (
        <p role="alert" className="mx-2 mt-0 mb-1 flex gap-2 rounded-sm bg-danger-soft px-2 py-1 text-2xs text-status-failed">
          <span>✖</span>
          <span className="min-w-0 break-words">{problem}</span>
          <CloseButton size="row" label="Dismiss" className="ml-auto" onClick={() => setProblem(null)} />
        </p>
      )}
      <ul
        role="tree"
        aria-label="Project files"
        onFocus={(e) => setLastRow(rowOf(e.target)?.dataset.row ?? null)}
        onKeyDown={onKeyDown}
        className={"m-0 min-h-10 list-none overflow-auto rounded-sm px-2 pb-2 " + (drag?.over === "" ? "outline-1 outline-ring outline-dashed -outline-offset-1" : "")}
        onDragOver={(e) => dragHandlers?.onOver("", e)}
        onDrop={(e) => dragHandlers?.onDrop("", e)}
      >
        {(creatingAt === "" || (creatingAt !== null && !dirExists)) && nameRow}
        {props.tree?.children?.map((e) => (
          <Node
            key={e.path}
            entry={e}
            depth={0}
            selected={props.selected}
            tabStop={tabStop}
            onOpen={props.onOpen}
            menuOpen={menu?.entry?.path}
            onMenu={openMenu}
            onRename={changes ? startRename : undefined}
            drag={dragHandlers}
            dropOver={drag?.over ?? null}
            dragging={drag?.entry.path ?? null}
            editing={editing}
            nameRow={dirExists ? nameRow : null}
            onSubmit={submit}
            onCancel={() => setEditing(null)}
            onEscape={actions.escape}
            refocus={actions.refocus}
            connectionTypes={connectionTypes}
            connectionIcons={connectionIcons}
            triggersOff={triggersOff}
            plugins={plugins}
            reveal={props.reveal ?? null}
            marks={props.marks}
            folders={folders}
          />
        ))}
      </ul>
      {menu && changes && (
        <ContextMenu
          menu={menu}
          projectDir={changes.projectDir}
          onClose={() => setMenu(null)}
          onCreate={startCreate}
          onFromTemplate={() => {
            setMenu(null);
            actions.setFromTemplate(true);
          }}
          onRename={startRename}
          onMove={actions.startMoveTo}
          onDelete={actions.startDelete}
          projectMissing={!!props.tree && !exists(projectFile)}
          onCreateProject={() => void actions.createProject()}
          onNewConnection={(dir) => startCreate("connection", dir)}
          onRunTests={(paths) => {
            setMenu(null);
            void runTests(paths);
          }}
        />
      )}
      <ExplorerDialogs actions={actions} drag={drag} all={all} onReload={props.onReload} changes={changes} />
    </section>
  );
}
