import type { ReactNode } from "react";
import { outcomeText, reasonText } from "../../links";
import type { ExecutorOutput } from "../../mapping";
import type { LinkEdgeData } from "../LinkEdge";
import { OutcomeSign } from "../LinkKinds";
import { tip } from "../ui/Tooltip";

/** Text of the sign of a result: ⊘ (with "false" for a condition), –, "true" for a followed condition; "· 3×" when evaluated more than once. */
export function outcomeChip(data?: LinkEdgeData): { text: ReactNode; yes: boolean } | null {
  const o = data?.outcome;
  if (!o?.result || data?.disabled) return null;
  const value = !data!.derived && o.kind === "expression" ? o.value : undefined;
  const times = o.evaluations > 1 ? ` · ${o.evaluations}×` : "";
  if (o.result === "not followed") return { text: <OutcomeSign value={value === false ? "false" + times : times} />, yes: false };
  if (o.result === "not evaluated") return { text: "–", yes: false };
  return value === true ? { text: "true" + times, yes: true } : null;
}

/** The sign of the result below the symbol: on short links there is no room to its right (mockup E23d). */
export function OutcomeChip(props: { id: string; data: LinkEdgeData; result: keyof typeof outcomeText; ne: boolean; selected: boolean; x: number; y: number }) {
  const { id, data, result, ne, selected, x, y } = props;
  const chip = outcomeChip(data);
  if (!chip) return null;
  return (
    // oxlint-disable-next-line runnel/raw-control -- sign on a link of the canvas
    <button
      type="button"
      data-testid={`link-outcome-${id}`}
      {...tip(`${outcomeText[result].join(" ")} · ${reasonText(data.outcome!)}\nClick for details`)}
      onClick={(e) => {
        // Not the click on the link, which opens its menu (mockup E6b).
        e.stopPropagation();
        data.onOutcome?.();
      }}
      className={
        "nodrag nopan pointer-events-auto absolute inline-flex h-4.5 cursor-pointer items-center gap-0.75 rounded-full border bg-card px-1.5 font-mono text-2xs leading-none font-semibold whitespace-nowrap shadow-sm " +
        (chip.yes ? "border-link-expression text-expression" : "border-border text-muted-foreground") +
        (ne ? " border-dashed" : "") +
        (data.cardOpen || selected ? " text-foreground outline-2 outline-offset-1 outline-node-selected" : "")
      }
      style={{ transform: `translate(-50%, 0) translate(${x}px, ${y + 13}px)` }}
    >
      {chip.text}
    </button>
  );
}

/** Pipelines: the records passed over the link in the last run (mockup S25a, state "run"). */
export function RowsChip(props: { id: string; rows: number; preview?: boolean; kind: string; info: boolean; x: number; y: number; sourceX: number; sourceY: number; targetX: number; targetY: number }) {
  const { id, kind, info, x, y, sourceX, sourceY, targetX, targetY } = props;
  const data = { rows: props.rows, preview: props.preview };
  return (
    <span
      data-testid={`rows-${id}`}
      {...tip(`${data.rows} ${data.rows === 1 ? "record" : "records"}`)}
      className="pointer-events-none absolute inline-flex h-5 items-center rounded-full border bg-card px-1.75 font-mono text-2xs leading-none font-semibold whitespace-nowrap tabular-nums shadow-sm"
      style={{
        // At the middle; on error and info links below their symbol.
        transform:
          kind === "error" || info
            ? `translate(-50%, -50%) translate(${x}px, ${y + 26}px)`
            : `translate(-50%, -50%) translate(${(sourceX + targetX) / 2}px, ${(sourceY + targetY) / 2}px)`,
        color: kind === "error" ? "var(--link-failure)" : "var(--foreground)",
        borderColor: kind === "error" ? "var(--link-failure)" : info ? "var(--link-always)" : "var(--border)",
        borderStyle: data.preview ? "dashed" : info ? "dotted" : undefined,
      }}
    >
      {data.rows.toLocaleString("en-US")}
    </span>
  );
}

const outputTitles: Record<ExecutorOutput, string> = {
  rows: "Output rows: the records from core.to-result of the pipeline",
  outputs: "Output outputs: the outputs of the workflow, one record per run that succeeded",
  results: "Output results: one record per run",
  main: "The incoming records, unchanged (every data link not named by an output)",
};

/** The output of an executor on its link, near the target where the links of one source have fanned out (mockup S56b, state executor). */
export function OutputChip(props: { id: string; output: ExecutorOutput; selected: boolean; x: number; y: number }) {
  const main = props.output === "main";
  return (
    <span
      data-testid={`output-${props.id}`}
      {...tip(outputTitles[props.output])}
      className={
        "pointer-events-none absolute inline-flex h-4.5 items-center rounded-full border bg-card px-1.75 font-mono text-2xs leading-none whitespace-nowrap shadow-sm " +
        (main ? "border-border font-medium text-muted-foreground" : "border-link-always font-semibold text-foreground") +
        (props.selected ? " outline-2 outline-offset-2 outline-node-selected" : "")
      }
      style={{ transform: `translate(-50%, -50%) translate(${props.x}px, ${props.y}px)` }}
    >
      {props.output}
    </span>
  );
}
