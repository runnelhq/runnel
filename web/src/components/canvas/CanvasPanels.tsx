import { Panel } from "@xyflow/react";
import { EyeIcon, LayoutIcon } from "../Icons";
import { Legend } from "../LinkResults";

/** The legend of the link results, next to the zoom buttons at the bottom (mockup E23d). */
export function LegendPanel(props: { legend: boolean; history: boolean; derived: boolean; onLegend: (on: boolean) => void }) {
  return (
    // Next to the zoom buttons at the bottom left; on a narrow canvas the legend wraps.
    <Panel position="bottom-right" style={{ maxWidth: "calc(100% - 150px)" }}>
      {props.legend ? (
        <Legend history={props.history} derived={props.derived} onHide={() => props.onLegend(false)} />
      ) : (
        // Hidden with ×: a small button brings it back (Nachtrag E23d2).
        <button
          type="button"
          title="Show the legend of the links"
          onClick={() => props.onLegend(true)}
          className="inline-flex h-5.5 cursor-pointer items-center rounded-sm border border-border bg-card px-2 text-2xs text-muted-foreground shadow-sm hover:text-foreground"
        >
          Legend
        </button>
      )}
    </Panel>
  );
}

/** The hints at the top right, one below the other: data preview and automatic layout (mockups E5, S44). */
export function HintsPanel(props: { preview?: { upTo: string; limit: number; onClose: () => void } | null; auto: string; pipeline: boolean }) {
  return (
    <Panel position="top-right" className="flex flex-col items-end gap-1.5">
      {props.preview && (
        <span
          data-testid="preview-hint"
          className="inline-flex h-6.5 items-center gap-1.5 rounded-full border border-border bg-card px-2.5 text-xs text-foreground shadow-sm"
        >
          <EyeIcon width={14} height={14} />
          Preview up to <b>{props.preview.upTo}</b> · first {props.preview.limit} records · nothing is written
          <button
            type="button"
            title="End the preview"
            aria-label="End the preview"
            onClick={props.preview.onClose}
            className="cursor-pointer border-0 bg-transparent p-0 text-muted-foreground hover:text-foreground"
          >
            ×
          </button>
        </span>
      )}
      {props.auto !== "none" && (
        <span
          data-testid="auto-layout"
          className="inline-flex h-6.5 items-center gap-1.5 rounded-full border border-border bg-card px-2.5 text-xs text-muted-foreground shadow-sm"
        >
          <LayoutIcon width={14} height={14} />
          {props.auto === "all"
            ? "Arranged automatically – the file has no layout yet"
            : `Some ${props.pipeline ? "transforms" : "actions"} have no position and were arranged automatically`}
        </span>
      )}
    </Panel>
  );
}
