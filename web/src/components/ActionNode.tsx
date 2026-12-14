import { Handle, NodeToolbar, Position, useStore, type Node, type NodeProps } from "@xyflow/react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { formatDuration, type ActionRun } from "../run";
import { idPattern, type Problem } from "../workflow";
import { ActionIcon, BracesIcon } from "./Icons";
import { JoinChip } from "../join";

export interface ActionNodeData extends Record<string, unknown> {
  id: string;
  type: string;
  /** The join of the action when it differs from the default of the project (mockup E26). */
  join?: string;
  /** Workflows: the action repeats for each entry of a list (forEach), parallel at a time. */
  forEach?: boolean;
  parallel?: number;
  /** Pipelines: instances of the transform (shown as a chip and a stack of cards when more than 1). */
  copies?: number;
  /** The type takes no incoming links: core.start, transforms of the category input. */
  noInput?: boolean;
  /**
   * Pipelines: the port for an info link at the top middle (mockup S23b) – "port" for transforms
   * that take lookup data or have an info link, "missing" (red) when such a transform has none.
   */
  info?: "port" | "missing";
  /** Tile colour (category of the action type); unknown types have none. */
  color?: string;
  problems: Problem[];
  onShowInYAML: (line: number) => void;
  /** The properties panel shows the problems; the popover at the node is then not needed. */
  problemsInPanel?: boolean;
  /** Ports accept new links (editable canvas). */
  connectable?: boolean;
  /** Starts editing the id (double-click on it). */
  onStartRename?: () => void;
  /** Status in the current or last run (mockup E8). */
  run?: ActionRun;
  /** The action has data in the last run started in the editor (mockup E23): entries of forEach, and how to show it. */
  stepData?: { entries?: number; onShow: () => void };
  /** Set while the id is edited: ids in use and the callback with the new id (null: keep). */
  rename?: { taken: Set<string>; onDone: (id: string | null) => void };
}

export type ActionNodeType = Node<ActionNodeData, "action">;

const severityRank = (ps: Problem[]) =>
  ps.some((p) => p.severity === "error") ? "error" : ps.length > 0 ? "warning" : null;

/** Run status: bar colour, symbol (design/README.md 3.2, 6.1). */
const runLook: Record<string, { bar: string; marker: string; symbol: string; label: string }> = {
  running: { bar: "bg-status-running", marker: "bg-status-running", symbol: "", label: "Running" },
  waiting: { bar: "bg-status-waiting", marker: "bg-status-waiting", symbol: "⧗", label: "Waiting for further incoming links" },
  succeeded: { bar: "bg-status-success", marker: "bg-status-success", symbol: "✔", label: "Succeeded" },
  failed: { bar: "bg-status-failed", marker: "bg-status-failed", symbol: "✖", label: "Failed" },
  cancelled: { bar: "bg-status-skipped", marker: "bg-status-skipped", symbol: "■", label: "Cancelled" },
  skipped: { bar: "", marker: "bg-status-skipped", symbol: "–", label: "Skipped" },
};

/** Seconds since the start, updated while the action runs. */
function useElapsed(started: number | undefined, running: boolean) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!running) return;
    const t = setInterval(() => setNow(Date.now()), 200);
    return () => clearInterval(t);
  }, [running]);
  return started && running ? Math.max(0, now - started) : undefined;
}

/** Distance between a node and the popover with its problems. */
const popoverOffset = 12;

/**
 * Where the popover with the problems of a node fits on the canvas: below the node, or above it when there is more
 * room there, with the height left on that side (the popover scrolls beyond it). Only followed while it is shown.
 */
function usePopoverRoom(shown: boolean, y: number, height: number): { below: boolean; height: number } {
  const space = useStore((s) => {
    if (!shown) return 0;
    const [, ty, zoom] = s.transform;
    const top = y * zoom + ty;
    const above = top - popoverOffset - 8;
    const below = s.height - (top + height * zoom) - popoverOffset - 8;
    // Positive: the room below, negative: the room above (more room there).
    return Math.round(below >= above ? Math.max(below, 0) : -Math.max(above, 0));
  });
  return { below: space >= 0, height: Math.max(Math.abs(space), 120) };
}

/** An action on the canvas: a card with category tile, id and type (mockup E5), and its run status (E8). */
export function ActionNode({ data, selected, positionAbsoluteY, height }: NodeProps<ActionNodeType>) {
  const run = data.run;
  const look = run && runLook[run.status];
  const elapsed = useElapsed(run?.started, run?.status === "running");
  const duration = run?.durationMs ?? elapsed;
  // During a run, its status has precedence over problems (decision for mockup E5).
  const severity = look ? null : severityRank(data.problems);
  const known = data.color !== undefined;
  const hasInput = data.type !== "core.start" && !data.noInput;
  const copies = data.copies && data.copies > 1 ? data.copies : 0;
  const showProblems = selected && data.problems.length > 0 && !data.rename && !data.problemsInPanel;
  const room = usePopoverRoom(showProblems, positionAbsoluteY, height ?? 0);
  const hasOutput = data.type !== "core.success" && data.type !== "core.abort";
  const border =
    severity === "error" ? "border-destructive" : severity === "warning" ? "border-warning" : "border-node-border";

  return (
    <div
      data-testid={`node-${data.id}`}
      data-severity={severity ?? undefined}
      data-run={run?.status}
      className={
        `relative flex h-13 w-44 items-center gap-2.5 rounded-lg border bg-node pr-3 pl-2.5 shadow-sm ${border}` +
        (selected ? " outline-2 outline-offset-1 outline-node-selected" : "") +
        (run && (run.status === "pending" || run.status === "skipped") ? " opacity-55" : "")
      }
      // Copies: a second card edge behind the node (mockup S25a).
      style={copies ? { boxShadow: "5px 5px 0 -1px var(--node), 5px 5px 0 0 var(--node-border), var(--rn-shadow-sm)" } : undefined}
    >
      {(data.join || copies > 0 || data.forEach) && (
        <span className="absolute -top-5.5 -left-0.5 flex gap-1">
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
      )}
      {hasInput && <Handle type="target" position={Position.Left} isConnectable={!!data.connectable} className="runnel-port" />}
      {data.info && (
        <Handle
          type="target"
          id="info"
          position={Position.Top}
          isConnectable={!!data.connectable}
          title={data.info === "missing" ? "No info link: drag a link from the transform with the lookup data here" : "Info link: lookup data"}
          data-testid={`info-port-${data.id}`}
          className={"runnel-port runnel-info-port" + (data.info === "missing" ? " missing" : "")}
        />
      )}
      <span
        className="grid size-7 shrink-0 place-items-center rounded-md"
        style={known ? { background: data.color, color: "var(--rn-tiefe-0)" } : { background: "var(--rn-tiefe-300)", color: "var(--rn-tiefe-800)" }}
      >
        <ActionIcon type={data.type} known={known} />
      </span>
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
            {data.noInput ? "" : `${run.counts.read} → `}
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
      {hasOutput && <Handle type="source" position={Position.Right} isConnectable={!!data.connectable} className="runnel-port" />}
      {look && (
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
      )}
      {data.stepData && (
        <button
          type="button"
          data-testid={`data-sign-${data.id}`}
          title="Data of the last run – click to show"
          aria-label={`Show the data of ${data.id}`}
          onClick={data.stepData.onShow}
          className={
            "nodrag absolute right-2.5 -bottom-2.25 inline-flex h-4.25 cursor-pointer items-center rounded-full border bg-card px-1.25 text-muted-foreground shadow-sm " +
            (selected ? "border-node-selected text-foreground" : "border-border")
          }
        >
          <BracesIcon width={10} height={10} />
        </button>
      )}
      {severity && (
        <span
          aria-label={severity === "error" ? "Error" : "Warning"}
          className={
            "absolute -top-2.25 -right-2.25 grid size-5 place-items-center rounded-full text-2xs font-bold text-tiefe-0 shadow-sm " +
            (severity === "error" ? "bg-destructive" : "bg-warnung-600")
          }
        >
          {severity === "error" ? "✖" : "⚠"}
        </span>
      )}
      <NodeToolbar isVisible={showProblems} position={room.below ? Position.Bottom : Position.Top} offset={popoverOffset}>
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
    </div>
  );
}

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

/**
 * Edits the id of an action (mockup E6b): Enter renames, Esc keeps the id; leaving the
 * field renames if the new id is valid.
 */
function RenameField(props: { id: string; taken: Set<string>; onDone: (id: string | null) => void }) {
  const [value, setValue] = useState(props.id);
  const done = useRef(false);
  const input = useRef<HTMLInputElement>(null);
  // React Flow shows a new node only once it has been measured; focus it as soon as it is visible.
  useEffect(() => {
    let frame = 0;
    let tries = 0;
    const focus = () => {
      const el = input.current;
      if (!el || done.current) return;
      el.focus();
      if (document.activeElement === el) el.select();
      else if (tries++ < 30) frame = requestAnimationFrame(focus);
    };
    focus();
    return () => cancelAnimationFrame(frame);
  }, []);
  const error = !idPattern.test(value)
    ? "Use letters, digits, - and _, starting with a letter"
    : value !== props.id && props.taken.has(value)
      ? `“${value}” is already used`
      : null;
  const finish = (id: string | null) => {
    if (done.current) return;
    done.current = true;
    props.onDone(id === props.id ? null : id);
  };
  return (
    <>
      <input
        ref={input}
        aria-label="Action id"
        aria-invalid={error !== null}
        value={value}
        onChange={(e) => setValue(e.target.value.trim())}
        onKeyDown={(e) => {
          e.stopPropagation();
          if (e.key === "Enter" && !error) finish(value);
          else if (e.key === "Escape") finish(null);
        }}
        onBlur={() => finish(error ? null : value)}
        className={
          "nodrag nopan -mt-0.5 -ml-1 block h-5.5 w-26 rounded-sm border bg-background px-1 text-sm font-semibold text-foreground outline-2 " +
          (error ? "border-destructive outline-danger-soft" : "border-ring outline-ring/25")
        }
      />
      <span
        role={error ? "alert" : undefined}
        className="absolute top-15 left-1/2 -translate-x-1/2 rounded-sm border border-border bg-card px-1.5 py-0.5 text-2xs whitespace-nowrap text-muted-foreground shadow-sm"
      >
        {error ? <span className="text-destructive">✖ {error}</span> : <>Enter: rename · Esc: keep “{props.id}” · letters, digits, - and _</>}
      </span>
    </>
  );
}
