import { Panel, useReactFlow, useViewport, type ConnectionLineComponentProps } from "@xyflow/react";
import { keyHint } from "../../shortcuts";
import { FitIcon, MinusIcon, NoteIcon, PlusIcon } from "../Icons";
import { linkPath } from "./paths";
import { IconButton } from "../ui/Button";

/** Dashed preview of a new link while it is drawn; new links are "On success". */
export function ConnectionLine({ fromX, fromY, toX, toY }: ConnectionLineComponentProps) {
  return (
    <path
      d={linkPath(fromX, fromY, toX, toY).path}
      fill="none"
      stroke="var(--link-success)"
      strokeWidth={2}
      strokeDasharray="6 4"
    />
  );
}

/** Preview of a new pipeline link: a data link (grey). */
export function DataConnectionLine({ fromX, fromY, toX, toY }: ConnectionLineComponentProps) {
  return <path d={linkPath(fromX, fromY, toX, toY).path} fill="none" stroke="var(--link-always)" strokeWidth={2} strokeDasharray="6 4" />;
}

/** Zoom buttons, "Add note" (mockup E41) and zoom level, bottom left. */
export function Controls(props: { onAddNote?: () => void }) {
  const { zoomIn, zoomOut, fitView } = useReactFlow();
  const { zoom } = useViewport();
  const look = "rounded-none! not-last:border-b-border!";
  return (
    <Panel position="bottom-left" className="flex items-end gap-2">
      <div className="flex flex-col overflow-hidden rounded-md border border-border bg-card shadow-sm">
        <IconButton size={30} label="Zoom in" className={look} onClick={() => zoomIn()}>
          <PlusIcon width={14} height={14} />
        </IconButton>
        <IconButton size={30} label="Zoom out" className={look} onClick={() => zoomOut()}>
          <MinusIcon width={14} height={14} />
        </IconButton>
        <IconButton size={30} label="Fit to view" className={look} onClick={() => fitView({ padding: 0.15, maxZoom: 1 })}>
          <FitIcon width={14} height={14} />
        </IconButton>
      </div>
      {props.onAddNote && (
        <div className="overflow-hidden rounded-md border border-border bg-card shadow-sm">
          <IconButton size={30} label="Add note" keys={keyHint("addNote")} className="rounded-none!" onClick={props.onAddNote}>
            <NoteIcon width={14} height={14} />
          </IconButton>
        </div>
      )}
      <span
        data-testid="zoom"
        className="inline-flex h-5.5 items-center rounded-sm border border-border bg-card px-2 font-mono text-2xs text-muted-foreground"
      >
        {Math.round(zoom * 100)} %
      </span>
    </Panel>
  );
}
