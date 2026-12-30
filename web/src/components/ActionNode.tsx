import { Handle, Position, useStore, type Node, type NodeProps } from "@xyflow/react";
import { useEffect, useState } from "react";
import { mappedKind } from "../mapping";
import type { ActionRun } from "../run";
import type { Problem } from "../workflow";
import { ActionIcon } from "./Icons";
import { popoverSpace, runLook, severityRank } from "./canvas/node";
import { DataSign, NodeChips, NodeText, OpenMapped, ProblemsPopover, RunMarker, SeverityMarker } from "./canvas/NodeParts";
import { tip } from "./ui/Tooltip";

export interface ActionNodeData extends Record<string, unknown> {
  id: string;
  type: string;
  /** The join of the action when it differs from the default of the project (mockup E26). */
  join?: string;
  /** Workflows: the action repeats for each entry of a list (forEach), parallel at a time. */
  forEach?: boolean;
  /** Pipelines: the pipeline a mapping runs or the workflow of a workflow executor (mockup S56b), as a chip with a button that opens it. */
  mapped?: string;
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

/**
 * Where the popover with the problems of a node fits on the canvas: below the node, or above it when there is more
 * room there, with the height left on that side (the popover scrolls beyond it). Only followed while it is shown.
 */
function usePopoverRoom(shown: boolean, y: number, height: number): { below: boolean; height: number } {
  const space = useStore((s) => {
    if (!shown) return 0;
    const [, ty, zoom] = s.transform;
    return popoverSpace(y * zoom + ty, height * zoom, s.height);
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
      {(data.join || copies > 0 || data.forEach || data.mapped) && <NodeChips data={data} copies={copies} />}
      {hasInput && <Handle type="target" position={Position.Left} isConnectable={!!data.connectable} className="runnel-port" />}
      {data.info && (
        <Handle
          type="target"
          id="info"
          position={Position.Top}
          isConnectable={!!data.connectable}
          {...tip(data.info === "missing" ? "No info link: drag a link from the transform with the lookup data here" : "Info link: lookup data")}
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
      <NodeText data={data} run={run} duration={duration} />
      {data.mapped && <OpenMapped name={data.mapped} kind={mappedKind(data.type)} id={data.id} selected={!!selected} />}
      {hasOutput && <Handle type="source" position={Position.Right} isConnectable={!!data.connectable} className="runnel-port" />}
      {look && <RunMarker run={run} />}
      {data.stepData && <DataSign id={data.id} selected={!!selected} onShow={data.stepData.onShow} />}
      {severity && <SeverityMarker severity={severity} />}
      <ProblemsPopover data={data} shown={showProblems} room={room} />
    </div>
  );
}
