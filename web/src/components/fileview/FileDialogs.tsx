import { Dialog } from "../Dialog";
import { ReloadIcon } from "../Icons";

/** Asked before a run when the file has unsaved changes: a run always uses the saved file. */
export function UnsavedDialog(props: { path: string; onCancel: () => void; onRunSaved: () => void; onSaveAndRun: () => void }) {
  return (
    <Dialog
      title="Save before running?"
      onCancel={props.onCancel}
      actions={[
        { label: "Cancel", onClick: props.onCancel },
        { label: "Run saved version", onClick: props.onRunSaved },
        { label: "Save and run", tone: "primary", onClick: props.onSaveAndRun },
      ]}
    >
      <p>
        <code className="text-xs">{props.path}</code> has unsaved changes. A run always uses the saved file.
      </p>
    </Dialog>
  );
}

/** Saving failed with 412: the file was changed outside the editor. */
export function ConflictDialog(props: { path: string; onCancel: () => void; onReload: () => void; onOverwrite: () => void }) {
  return (
    <Dialog
      title="File changed outside the editor"
      onCancel={props.onCancel}
      actions={[
        { label: "Cancel", onClick: props.onCancel },
        {
          label: (
            <>
              <ReloadIcon width={14} height={14} />
              Reload
            </>
          ),
          onClick: props.onReload,
        },
        { label: "Overwrite", tone: "danger", onClick: props.onOverwrite },
      ]}
    >
      <p>
        <code className="text-xs">{props.path}</code> was changed after you opened it – for example in another browser, a text
        editor or by <code className="text-xs">git pull</code>. Your changes have not been saved yet.
      </p>
      <ul>
        <li>
          <b>Reload</b> shows the file as it is now; your unsaved changes are discarded.
        </li>
        <li>
          <b>Overwrite</b> saves your version; the other changes are lost.
        </li>
      </ul>
    </Dialog>
  );
}
