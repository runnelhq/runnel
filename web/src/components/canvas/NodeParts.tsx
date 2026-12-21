import { NodeToolbar, Position } from "@xyflow/react";
import { useContext, type ReactNode } from "react";
import { JoinChip } from "../../join";
import { formatDuration, type ActionRun } from "../../run";
import type { ActionNodeData } from "../ActionNode";
import { blocksOf, useProjectFiles } from "../../files";
import { CanvasFile, mappedKind, openMapped } from "../../mapping";
import { BracesIcon, ExternalIcon, PipelineIcon, WorkflowIcon } from "../Icons";
import { popoverOffset, runLook } from "./node";
import { RenameField } from "./RenameField";

/** A chip above a node for a setting that changes how it runs (forEach, copies; join: JoinChip). */
function Chip(props: { title: string; testId?: string; children: ReactNode }) {
  return (
    <span
      title={props.title}
      data-testid={props.testId}
      className="inline-flex h-4.5 items-center rounded-sm border border-border bg-card px-1.5 font-mono text-[10px] font-medium whitespace-nowrap text-muted-foreground"
    >
      {props.children}
    </span>
  );
}

/** The chips above a node: the pipeline of a mapping, join, forEach, copies. */
export function NodeChips(props: { data: ActionNodeData; copies: number }) {
  const { data, copies } = props;
  return (
    <span className="absolute -top-5.5 -left-0.5 flex gap-1">
      {data.mapped && (
        <Chip title={`Runs the ${mappedKind(data.type)} ${data.mapped}`} testId="mapped">
          {mappedKind(data.type) === "workflow" ? <WorkflowIcon width={11} height={11} className="mr-1" /> : <PipelineIcon width={11} height={11} className="mr-1" />}
          {data.mapped}
        </Chip>
      )}
      {data.join && <JoinChip mode={data.join} />}
      {data.forEach && (
        <Chip title="Runs once for each entry of a list (forEach)" testId="for-each">
          ↻ for each{data.parallel && data.parallel > 1 ? ` · ${data.parallel} at a time` : ""}
          {data.stepData?.entries !== undefined ? ` · ${data.stepData.entries.toLocaleString("en-US")}` : ""}
        </Chip>
      )}
      {copies > 0 && (
        <Chip title={`copies: ${copies}`} testId="copies">
          ×{copies} copies
        </Chip>
      )}
    </span>
  );
}

/** The button in a mapping or executor that opens its pipeline or workflow (mockup S56b); none while it is not found. */
export function OpenMapped(props: { name: string; kind: "pipeline" | "workflow"; id: string; selected: boolean }) {
  const files = useProjectFiles();
  const from = useContext(CanvasFile);
  const file = blocksOf(files, props.kind).find((b) => b.name === props.name)?.path;
  if (!file) return null;
  return (
    <button
      type="button"
      data-testid="open-mapped"
      title={`Open ${props.name} (double-click)`}
      aria-label={`Open ${props.kind} ${props.name}`}
      onClick={(e) => {
        e.stopPropagation();
        openMapped(file, from ? { path: from, action: props.id } : null);
      }}
      onDoubleClick={(e) => e.stopPropagation()}
      className={
        "nodrag ml-auto grid size-5.5 shrink-0 cursor-pointer place-items-center rounded-sm border bg-transparent p-0 text-muted-foreground hover:bg-muted hover:text-foreground" +
        (props.selected ? " border-border bg-background text-foreground" : " border-transparent")
      }
    >
      <ExternalIcon width={13} height={13} />
    </button>
  );
}

/** The id (or the field to rename it) and below it the type with the duration, or the records of the last run. */
export function NodeText(props: { data: ActionNodeData; run?: ActionRun; duration?: number }) {
  const { data, run, duration } = props;
  return (
    <span className="min-w-0 leading-tight">
      {data.rename ? (
        <RenameField id={data.id} {...data.rename} />
      ) : (
        <span
          className="block truncate font-semibold"
          title={data.onStartRename ? "Double-click to rename" : undefined}
          onDoubleClick={
            data.onStartRename &&
            ((e) => {
              e.stopPropagation(); // not also "Open definition" of the step
              data.onStartRename!();
            })
          }
        >
          {data.id}
        </span>
      )}
      {run?.counts ? (
        // Records of the last run instead of the type (mockup S25a, state "run"): read → written, errors with ✖.
        <span
          data-testid="counts"
          title={`read ${run.counts.read}, written ${run.counts.written}, errors ${run.counts.errors ?? 0}`}
          className="block truncate font-mono text-2xs text-foreground tabular-nums"
        >
          {/* An input, or core.from-result, which gets the records of its caller (mockup S56b, state inner): only what it wrote. */}
          {data.noInput || data.type === "core.from-result" ? "" : `${run.counts.read} → `}
          {run.counts.written}
          {run.counts.errors ? <span className="text-destructive"> · ✖ {run.counts.errors}</span> : null}
        </span>
      ) : (
      <span className="block truncate font-mono text-2xs text-muted-foreground">
        {data.type}
        {duration !== undefined && (
          <>
            {" · "}
            <span className="text-foreground" data-testid="duration">
              {formatDuration(duration)}
            </span>
          </>
        )}
      </span>
      )}
    </span>
  );
}

/** The status of the run: a bar at the bottom and a marker at the top right (mockup E8). */
export function RunMarker(props: { run: ActionRun }) {
  const run = props.run;
  const look = runLook[run.status];
  return (
    <>
      <span
        className={
          "absolute right-1.5 -bottom-px left-1.5 h-0.75 rounded-t-[3px] " +
          (run.status === "skipped" ? "border-t-[3px] border-dashed border-status-skipped" : look.bar)
        }
      />
      <span
        role="img"
        aria-label={look.label}
        title={run.error ? `${look.label}: ${run.error}` : look.label}
        className={`absolute -top-2.25 -right-2.25 grid size-5 place-items-center rounded-full text-2xs font-bold text-tiefe-0 shadow-sm ${look.marker}`}
      >
        {run.status === "running" ? (
          <span className="runnel-spin block size-2.5 rounded-full border-2 border-current border-r-transparent" />
        ) : (
          look.symbol
        )}
      </span>
    </>
  );
}

/** The sign of a node with data in the last run (mockup E23). */
export function DataSign(props: { id: string; selected: boolean; onShow: () => void }) {
  return (
    <button
      type="button"
      data-testid={`data-sign-${props.id}`}
      title="Data of the last run – click to show"
      aria-label={`Show the data of ${props.id}`}
      onClick={props.onShow}
      className={
        "nodrag absolute right-2.5 -bottom-2.25 inline-flex h-4.25 cursor-pointer items-center rounded-full border bg-card px-1.25 text-muted-foreground shadow-sm " +
        (props.selected ? "border-node-selected text-foreground" : "border-border")
      }
    >
      <BracesIcon width={10} height={10} />
    </button>
  );
}

/** The marker of the worst problem of a node. */
export function SeverityMarker(props: { severity: string }) {
  const severity = props.severity;
  return (
    <span
      aria-label={severity === "error" ? "Error" : "Warning"}
      className={
        "absolute -top-2.25 -right-2.25 grid size-5 place-items-center rounded-full text-2xs font-bold text-tiefe-0 shadow-sm " +
        (severity === "error" ? "bg-destructive" : "bg-warnung-600")
      }
    >
      {severity === "error" ? "✖" : "⚠"}
    </span>
  );
}

/** The problems of the selected node in a popover below or above it. */
export function ProblemsPopover(props: { data: ActionNodeData; shown: boolean; room: { below: boolean; height: number } }) {
  const { data, room } = props;
  return (
    <NodeToolbar isVisible={props.shown} position={room.below ? Position.Bottom : Position.Top} offset={popoverOffset}>
      <div
        role="dialog"
        aria-label={`Problems of ${data.id}`}
        style={{ maxHeight: room.height }}
        className="w-72 overflow-y-auto rounded-lg border border-border bg-popover px-3.5 py-3 text-xs text-popover-foreground shadow-md"
      >
        <h4 className="m-0 mb-1.5 text-xs font-semibold">{data.id}</h4>
        {data.problems.map((p, i) => (
          <div key={i} className="mt-1.5 grid grid-cols-[16px_1fr] gap-1.5">
            <span className={p.severity === "error" ? "text-destructive" : "text-warning"}>
              {p.severity === "error" ? "✖" : "⚠"}
            </span>
            <span>
              {p.message}
              {p.line && (
                <span className="block font-mono text-muted-foreground">
                  line {p.line}
                  {p.column ? `, column ${p.column}` : ""}
                </span>
              )}
            </span>
          </div>
        ))}
        {data.problems[0]?.line && (
          <button
            type="button"
            onClick={() => data.onShowInYAML(data.problems[0].line!)}
            className="mt-2 ml-5.5 cursor-pointer border-0 bg-transparent p-0 text-xs text-muted-foreground hover:text-foreground"
          >
            Show in YAML ›
          </button>
        )}
      </div>
    </NodeToolbar>
  );
}
