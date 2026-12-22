import type { ReactNode } from "react";
import { keyHint } from "../../shortcuts";
import { CompositeIcon, CopyIcon, CutIcon, PasteIcon, PipelineIcon, TrashIcon } from "../Icons";
import { Menu, MenuItem, MenuLine } from "../Menu";

/** Context menu of the selected actions or of the free canvas (mockup E16, state "copy"). */
export function ContextMenu(props: {
  x: number;
  y: number;
  ids: string[];
  pipeline: boolean;
  /** The file of the selected step if it is a composite action: "Open definition" (mockup E44a); a mapping: "Open pipeline" (S56b). */
  definition: string | null;
  onOpenDefinition: () => void;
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
    <MenuItem
      label={label}
      icon={icon}
      hint={key}
      disabled={disabled}
      danger={danger}
      onClick={() => {
        props.onClose();
        run();
      }}
    />
  );
  return (
    <Menu
      label={ids.length > 0 ? `${ids.length} ${noun}${ids.length === 1 ? "" : "s"}` : "Canvas"}
      onClose={props.onClose}
      className="absolute z-10 min-w-55"
      style={{ left: props.x, top: props.y }}
      onContextMenu={(e) => e.preventDefault()}
    >
      {props.definition && (
        <>
          {props.definition.endsWith(".pipeline.yaml")
            ? item("Open pipeline", keyHint("openDefinition"), <PipelineIcon width={15} height={15} />, props.onOpenDefinition)
            : item("Open definition", keyHint("openDefinition"), <CompositeIcon width={15} height={15} />, props.onOpenDefinition)}
          <MenuLine />
        </>
      )}
      {ids.length > 0 && props.onExtract && (
        <>
          {item("Save as building block…", "", <CompositeIcon width={15} height={15} />, props.onExtract)}
          <MenuLine />
        </>
      )}
      {ids.length > 0 && item("Cut", keyHint("clipboard", undefined, 1), <CutIcon width={15} height={15} />, () => props.onClipboard("cut"))}
      {ids.length > 0 && item("Copy", keyHint("clipboard"), <CopyIcon width={15} height={15} />, () => props.onClipboard("copy"))}
      {item("Paste", keyHint("clipboard", undefined, 2), <PasteIcon width={15} height={15} />, props.onPaste, !props.canPaste)}
      {ids.length > 0 && (
        <>
          <MenuLine />
          {item("Delete", "Del", <TrashIcon width={15} height={15} />, props.onDelete, false, true)}
        </>
      )}
    </Menu>
  );
}
