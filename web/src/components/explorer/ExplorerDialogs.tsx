import { createFile, projectFile, type Entry } from "../../files";
import type { ExplorerChanges } from "../Explorer";
import { Dialog } from "../Dialog";
import { FolderIcon, KindIcon, TrashIcon } from "../Icons";
import { NewConnectionDialog } from "../NewConnection";
import { NewTriggerDialog } from "../NewTrigger";
import { TemplatesDialog } from "../templates/TemplatesDialog";
import { MoveDialog, ReferencesDialog } from "./MoveDialogs";
import type { Drag } from "./tree";
import type { useFileActions } from "./useFileActions";

/** The dialogs of the explorer (new connection, template, trigger; move, references, delete) and the hint while dragging. */
export function ExplorerDialogs(props: {
  actions: ReturnType<typeof useFileActions>;
  drag: Drag | null;
  all: Entry[];
  onReload: () => void;
  changes?: ExplorerChanges;
}) {
  const { drag, all, onReload, changes } = props;
  const { newConnection, setNewConnection, newTrigger, setNewTrigger, fromTemplate, setFromTemplate, createdTemplate, exists, sameName } = props.actions;
  const { moveTo, setMoveTo, startMove, moving, setMoving, move, deleting, setDeleting, confirmDelete } = props.actions;
  return (
    <>
      {newConnection !== null && changes && (
        <NewConnectionDialog
          dir={newConnection}
          exists={exists}
          sameName={sameName}
          onCancel={() => setNewConnection(null)}
          onCreate={async (path, text) => {
            try {
              await createFile(path, text);
            } catch (err) {
              return err instanceof Error ? err.message : String(err);
            }
            setNewConnection(null);
            onReload();
            changes.onCreated(path);
            return null;
          }}
        />
      )}
      {fromTemplate && changes && <TemplatesDialog exists={exists} onCancel={() => setFromTemplate(false)} onCreated={createdTemplate} projectUnsaved={() => changes.isDirty(projectFile)} />}
      {newTrigger !== null && changes && (
        <NewTriggerDialog
          dir={newTrigger}
          files={all.filter((e) => e.type === "file").map((e) => e.path)}
          exists={exists}
          sameName={sameName}
          onCancel={() => setNewTrigger(null)}
          onCreate={async (path, text) => {
            try {
              await createFile(path, text);
            } catch (err) {
              return err instanceof Error ? err.message : String(err);
            }
            setNewTrigger(null);
            onReload();
            changes.onCreated(path);
            return null;
          }}
        />
      )}
      {drag?.over != null && (
        <div
          aria-hidden="true"
          style={{ left: drag.x + 14, top: drag.y + 10 }}
          className="pointer-events-none fixed z-50 inline-flex items-center gap-1.5 rounded-md border border-border bg-popover px-2.5 py-1 text-xs text-popover-foreground shadow-md"
        >
          {drag.entry.type === "dir" ? <FolderIcon width={14} height={14} /> : <KindIcon kind={drag.entry.kind} width={14} height={14} />}
          {drag.entry.name}
          <small className="text-muted-foreground">→ {drag.over === "" ? "project" : drag.over + "/"}</small>
        </div>
      )}
      {moveTo && (
        <MoveDialog
          entry={moveTo}
          folders={all.filter((e) => e.type === "dir").map((e) => e.path)}
          exists={exists}
          onCancel={() => setMoveTo(null)}
          onReload={onReload}
          onMove={(dir) => {
            const entry = moveTo;
            setMoveTo(null);
            void startMove(entry.path, (dir ? dir + "/" : "") + entry.name, false);
          }}
        />
      )}
      {moving && (
        <ReferencesDialog
          moving={moving}
          isDirty={(f) => !!changes?.isDirty(f)}
          onChoose={(chosen) => setMoving({ ...moving, chosen })}
          onCancel={() => setMoving(null)}
          onMove={(all) => void move(moving.from, moving.to, all ? moving.refs.filter((_, i) => moving.chosen.has(i)) : [])}
        />
      )}
      {deleting && (
        <Dialog
          title={`Delete ${deleting.entry.name}?`}
          icon={<TrashIcon width={15} height={15} />}
          iconClass="bg-danger-soft text-status-failed"
          onCancel={() => setDeleting(null)}
          actions={[
            { label: "Cancel", onClick: () => setDeleting(null) },
            { label: "Delete", tone: "danger", onClick: () => void confirmDelete(), disabled: deleting.refs === null },
          ]}
        >
          <p>{deleting.entry.type === "dir" ? "The empty folder is deleted." : "The file is deleted from the project folder; this cannot be undone in the editor."}</p>
          {deleting.refs && deleting.refs.length > 0 && (
            <div data-testid="references" className="mb-3 rounded-md bg-warning-soft px-2.5 py-2 text-xs text-foreground">
              <b className="text-warning">
                ⚠ {deleting.refs.length} {deleting.refs.length === 1 ? "file refers" : "files refer"} to it
              </b>{" "}
              and will report it as missing:
              <ul className="mt-1 mb-0 list-disc pl-4.5">
                {deleting.refs.map((r, i) => (
                  <li key={i}>
                    <span className="font-mono text-2xs">{r.file}</span> – {r.what}
                  </li>
                ))}
              </ul>
            </div>
          )}
          {deleting.entry.type === "file" && <p className="mb-0">Its tab is closed. Unsaved changes in it are lost.</p>}
        </Dialog>
      )}
    </>
  );
}
