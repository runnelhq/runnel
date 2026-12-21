import type { ReactNode } from "react";
import { openFile } from "../../reference";
import { keyHint } from "../../shortcuts";
import { CompositeIcon, CopyIcon, CutIcon, PasteIcon, PipelineIcon, TrashIcon } from "../Icons";

/** Context menu of the selected actions or of the free canvas (mockup E16, state "copy"). */
export function ContextMenu(props: {
  x: number;
  y: number;
  ids: string[];
  pipeline: boolean;
  /** The file of the selected step if it is a composite action: "Open definition" (mockup E44a); a mapping: "Open pipeline" (S56b). */
  definition: string | null;
  canPaste: boolean;
  onClose: () => void;
  onClipboard: (op: "copy" | "cut") => void;
  /** "Save as building block…" (mockup E45, state "select"). */
  onExtract?: () => void;
  onPaste: () => void;
  onDelete: () => void;
}) {
  const { ids, pipeline } = props;
  const noun = pipeline ? "transform" : "action";
  const item = (label: string, key: string, icon: ReactNode, run: () => void, disabled = false, danger = false) => (
    <button
      type="button"
      role="menuitem"
      disabled={disabled}
      onClick={() => {
        props.onClose();
        run();
      }}
      className={
        "flex h-7.5 w-full cursor-pointer items-center gap-2.5 rounded-sm border-0 bg-transparent px-2 text-left hover:bg-muted disabled:cursor-default disabled:opacity-55 disabled:hover:bg-transparent " +
        (danger ? "text-destructive" : "")
      }
    >
      <span className={danger ? "" : "text-muted-foreground"}>{icon}</span>
      {label}
      <span className="ml-auto font-mono text-[10px] text-muted-foreground">{key}</span>
    </button>
  );
  return (
    <div
      role="menu"
      aria-label={ids.length > 0 ? `${ids.length} ${noun}${ids.length === 1 ? "" : "s"}` : "Canvas"}
      className="absolute z-10 w-49 rounded-lg border border-border bg-popover p-1 text-sm text-popover-foreground shadow-md"
      style={{ left: props.x, top: props.y }}
      onContextMenu={(e) => e.preventDefault()}
    >
      {props.definition && (
        <>
          {props.definition.endsWith(".pipeline.yaml")
            ? item("Open pipeline", keyHint("openDefinition"), <PipelineIcon width={15} height={15} />, () => openFile(props.definition!))
            : item("Open definition", keyHint("openDefinition"), <CompositeIcon width={15} height={15} />, () => openFile(props.definition!))}
          <hr className="mx-0 my-1 border-0 border-t border-border" />
        </>
      )}
      {ids.length > 0 && props.onExtract && (
        <>
          {item("Save as building block…", "", <CompositeIcon width={15} height={15} />, props.onExtract)}
          <hr className="mx-0 my-1 border-0 border-t border-border" />
        </>
      )}
      {ids.length > 0 && item("Cut", keyHint("clipboard", undefined, 1), <CutIcon width={15} height={15} />, () => props.onClipboard("cut"))}
      {ids.length > 0 && item("Copy", keyHint("clipboard"), <CopyIcon width={15} height={15} />, () => props.onClipboard("copy"))}
      {item("Paste", keyHint("clipboard", undefined, 2), <PasteIcon width={15} height={15} />, props.onPaste, !props.canPaste)}
      {ids.length > 0 && (
        <>
          <hr className="mx-0 my-1 border-0 border-t border-border" />
          {item("Delete", "Del", <TrashIcon width={15} height={15} />, props.onDelete, false, true)}
        </>
      )}
    </div>
  );
}
