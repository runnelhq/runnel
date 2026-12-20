import { Panel, useReactFlow, useViewport, type ConnectionLineComponentProps } from "@xyflow/react";
import { FitIcon, MinusIcon, PlusIcon } from "../Icons";
import { linkPath } from "./paths";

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

/** Zoom buttons and zoom level, bottom left. */
export function Controls() {
  const { zoomIn, zoomOut, fitView } = useReactFlow();
  const { zoom } = useViewport();
  const button =
    "grid size-7.5 cursor-pointer place-items-center border-0 border-b border-border bg-transparent text-muted-foreground last:border-b-0 hover:bg-muted hover:text-foreground";
  return (
    <Panel position="bottom-left" className="flex items-end gap-2">
      <div className="flex flex-col overflow-hidden rounded-md border border-border bg-card shadow-sm">
        <button type="button" title="Zoom in" aria-label="Zoom in" className={button} onClick={() => zoomIn()}>
          <PlusIcon width={14} height={14} />
        </button>
        <button type="button" title="Zoom out" aria-label="Zoom out" className={button} onClick={() => zoomOut()}>
          <MinusIcon width={14} height={14} />
        </button>
        <button
          type="button"
          title="Fit to view"
          aria-label="Fit to view"
          className={button}
          onClick={() => fitView({ padding: 0.15, maxZoom: 1 })}
        >
          <FitIcon width={14} height={14} />
        </button>
      </div>
      <span
        data-testid="zoom"
        className="inline-flex h-5.5 items-center rounded-sm border border-border bg-card px-2 font-mono text-2xs text-muted-foreground"
      >
        {Math.round(zoom * 100)} %
      </span>
    </Panel>
  );
}
