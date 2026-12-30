import { useEffect, useState } from "react";
import { tileColor, useCatalog } from "../catalog";
import { nodeHeight, nodeWidth, type Workflow } from "../workflow";
import { ActionIcon } from "./Icons";
import { tip } from "./ui/Tooltip";

/** How a step of the target workflow appears on the path of a test (mockup E46a). */
export interface PathStep {
  status?: string;
  mock: boolean;
  /** ran: or skipped: of the test names the step and it did not end that way. */
  failed?: string;
}

const markerOf: Record<string, { symbol: string; bg: string; label: string }> = {
  succeeded: { symbol: "✔", bg: "bg-status-success text-background", label: "ran" },
  failed: { symbol: "✖", bg: "bg-status-failed text-background", label: "failed" },
  skipped: { symbol: "–", bg: "bg-status-skipped text-tiefe-0", label: "skipped" },
  mock: { symbol: "M", bg: "bg-primary text-primary-foreground", label: "mock" },
};

const scale = 0.82;
const margin = 28;

/**
 * The path of a workflow test on a small canvas that cannot be changed: which steps ran,
 * which were skipped and which were mocks; a step named under ran: or skipped: that did
 * not end that way has a red outline and says why.
 */
export function TestPath(props: { graph: Workflow; steps: Record<string, PathStep> }) {
  const { graph, steps } = props;
  const catalog = useCatalog("workflow");
  // dagre comes with the canvas (layout.ts); it is loaded only when a path is shown.
  const [positions, setPositions] = useState<Map<string, { x: number; y: number }> | null>(null);
  useEffect(() => {
    let live = true;
    void import("../layout").then((m) => live && setPositions(m.place(graph).positions));
    return () => {
      live = false;
    };
  }, [graph]);
  const actions = graph.actions ?? [];
  if (!positions) return <div className="h-48 rounded-md border border-border bg-canvas" aria-busy="true" />;
  const xs = actions.map((a) => positions.get(a.id)?.x ?? 0);
  const ys = actions.map((a) => positions.get(a.id)?.y ?? 0);
  const left = Math.min(0, ...xs);
  const top = Math.min(0, ...ys);
  const at = (id: string) => {
    const p = positions.get(id) ?? { x: 0, y: 0 };
    return { x: p.x - left, y: p.y - top };
  };
  const width = Math.max(...xs, 0) - left + nodeWidth + 20;
  const height = Math.max(...ys, 0) - top + nodeHeight + 20;
  const skippedStep = (id: string) => steps[id]?.status === "skipped" || !steps[id]?.status;
  return (
    <div
      data-testid="test-path"
      className="relative overflow-auto rounded-md border border-border bg-canvas bg-[radial-gradient(circle,var(--canvas-grid)_1px,transparent_1.2px)] bg-size-[16px_16px]"
      style={{ height: Math.min(320, height * scale + 2 * margin) }}
    >
      <div className="absolute top-2 right-2.5 flex gap-3 text-2xs text-muted-foreground">
        {(["succeeded", "skipped", "mock"] as const).map((k) => (
          <span key={k} className="inline-flex items-center gap-1">
            <i className={`inline-grid size-4 place-items-center rounded-full text-2xs font-bold not-italic ${markerOf[k].bg}`}>{markerOf[k].symbol}</i>
            {markerOf[k].label}
          </span>
        ))}
      </div>
      <div className="absolute" style={{ left: margin, top: margin, width, height, transform: `scale(${scale})`, transformOrigin: "0 0" }}>
        <svg className="absolute top-0 left-0 overflow-visible" width={width} height={height}>
          {(graph.links ?? []).map((l, i) => {
            const a = at(l.from);
            const b = at(l.to);
            const x1 = a.x + nodeWidth;
            const y1 = a.y + nodeHeight / 2;
            const x2 = b.x;
            const y2 = b.y + nodeHeight / 2;
            const skipped = skippedStep(l.to);
            return (
              <path
                key={i}
                d={`M${x1} ${y1} C ${x1 + 30} ${y1}, ${x2 - 30} ${y2}, ${x2} ${y2}`}
                fill="none"
                strokeWidth={2}
                stroke={skipped ? "var(--status-skipped)" : "var(--link-success)"}
                strokeDasharray={skipped ? "5 5" : undefined}
              />
            );
          })}
        </svg>
        {actions.map((a) => {
          const p = at(a.id);
          const s = steps[a.id] ?? { mock: false };
          const d = catalog.get(a.type);
          const marker = s.mock ? markerOf.mock : s.status ? markerOf[s.status] : undefined;
          const faded = !s.mock && (s.status === "skipped" || !s.status);
          return (
            <div
              key={a.id}
              data-testid={`path-${a.id}`}
              data-status={s.mock ? "mock" : (s.status ?? "none")}
              className={
                "absolute flex items-center gap-2.5 rounded-lg bg-node pr-3 pl-2.5 shadow-sm " +
                (s.mock ? "border-[1.5px] border-dashed border-primary" : faded ? "border border-dashed border-node-border" : "border border-node-border") +
                (s.failed ? " outline-2 outline-offset-2 outline-destructive" : faded ? " opacity-60" : "")
              }
              style={{ left: p.x, top: p.y, width: nodeWidth, height: nodeHeight }}
            >
              <span
                className="grid size-7 shrink-0 place-items-center rounded-md"
                style={d ? { background: tileColor(d), color: "var(--rn-tiefe-0)" } : { background: "var(--rn-tiefe-300)", color: "var(--rn-tiefe-800)" }}
              >
                <ActionIcon type={a.type} known={!!d} />
              </span>
              <span className="min-w-0 leading-tight">
                <span className="block truncate font-semibold">{a.id}</span>
                <span className="block truncate font-mono text-2xs text-muted-foreground">{a.type}</span>
              </span>
              {marker && (
                <span role="img" aria-label={marker.label} {...tip(marker.label)} className={`absolute -top-2.25 -right-2.25 grid size-5 place-items-center rounded-full text-2xs font-bold shadow-sm ${marker.bg}`}>
                  {marker.symbol}
                </span>
              )}
              {s.failed && (
                <span className="absolute -bottom-2.5 left-2.5 inline-flex h-4.5 items-center gap-1 rounded-full bg-destructive px-1.5 text-2xs font-semibold whitespace-nowrap text-destructive-foreground shadow-sm">
                  ✖ {s.failed}
                </span>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}
