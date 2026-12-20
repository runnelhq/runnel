import mark from "../../../design/logo/runnel-mark.svg";
import { Dialog } from "../components/Dialog";
import { PipelineIcon, TemplateIcon, WorkflowIcon } from "../components/Icons";
import { blockKindOf } from "../files";
import type { CreatedTemplate } from "../templates";

const startButton = "inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border px-2.5 text-xs font-medium whitespace-nowrap";

/** The message after creating a template (E32c2, mockup E32b, state created). */
export function CreatedToast(props: { created: CreatedTemplate }) {
  const { template, name, result } = props.created;
  const triggers = result.files.filter((f) => blockKindOf(f) === "trigger").length;
  return (
    <div role="status" className="absolute right-4 bottom-4 z-30 flex max-w-105 gap-2.5 rounded-md border border-border bg-popover px-3 py-2.5 text-xs text-popover-foreground shadow-md">
      <span className="font-bold text-success">✔</span>
      <div>
        Created <b>{name}</b> from {template.name}: {result.files.length === 1 ? "1 file" : `${result.files.length} files`}.
        <small className="mt-0.5 block text-2xs text-muted-foreground">
          Nothing was run{triggers === 0 ? "" : triggers === 1 ? "; the trigger is off" : "; the triggers are off"}. The recipe beside the canvas lists what to do next.
        </small>
      </div>
    </div>
  );
}

/**
 * The canvas without an open file: in an empty project (E32c2, mockup E32b, state entry) the start from scratch or
 * from a template, else the hint to open a file.
 */
export function NoFile(props: { empty: boolean; onCreate: (what: "template" | "workflow" | "pipeline") => void }) {
  if (props.empty) {
    return (
      <div className="grid flex-1 place-items-center bg-canvas bg-[radial-gradient(circle,var(--canvas-grid)_1px,transparent_1.2px)] bg-size-[16px_16px] p-8">
        <div className="w-125 max-w-full rounded-xl border border-border bg-card px-6 py-5.5 text-xs shadow-sm">
          <h2 className="m-0 mb-1 text-md font-semibold">Start your project</h2>
          <p className="m-0 mb-3.5 text-muted-foreground">
            Create a workflow or pipeline from scratch, or start from a template: ready-made solutions with their files, settings and a recipe.
          </p>
          <div className="flex flex-wrap gap-2">
            <button type="button" className={startButton + " border-primary bg-primary text-primary-foreground"} onClick={() => props.onCreate("template")}>
              <TemplateIcon width={13} height={13} />
              New from template…
            </button>
            <button type="button" className={startButton + " border-input bg-background hover:bg-muted"} onClick={() => props.onCreate("workflow")}>
              <WorkflowIcon width={13} height={13} />
              New workflow
            </button>
            <button type="button" className={startButton + " border-input bg-background hover:bg-muted"} onClick={() => props.onCreate("pipeline")}>
              <PipelineIcon width={13} height={13} />
              New pipeline
            </button>
          </div>
        </div>
      </div>
    );
  }
  return (
    <div className="grid flex-1 place-items-center p-8">
      <div className="max-w-105 text-center">
        <img src={mark} alt="" width={48} height={48} className="mx-auto" />
        <h2 className="mt-4 mb-1 text-md font-semibold">No file open</h2>
        <p className="m-0 text-muted-foreground">Select a workflow or another file in the explorer to view it.</p>
      </div>
    </div>
  );
}

/** "Save changes?" before closing a file with unsaved changes (decision for mockup E6a). */
export function SaveChanges(props: { path: string; onCancel: () => void; onDiscard: () => void; onSave: () => Promise<void> }) {
  return (
    <Dialog
      title="Save changes?"
      onCancel={props.onCancel}
      actions={[
        // Cancel keeps this file and the ones still waiting open.
        { label: "Cancel", onClick: props.onCancel },
        { label: "Don’t save", onClick: props.onDiscard },
        { label: "Save", tone: "primary", onClick: props.onSave },
      ]}
    >
      <p>
        <code className="text-xs">{props.path}</code> has unsaved changes. They are lost if you close the file without
        saving.
      </p>
    </Dialog>
  );
}
