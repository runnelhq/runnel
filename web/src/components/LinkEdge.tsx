import { BaseEdge, EdgeLabelRenderer, type Edge, type EdgeProps } from "@xyflow/react";
import type { Descriptor } from "../catalog";
import type { LinkOutcome } from "../links";
import type { ExecutorOutput } from "../mapping";
import type { LinkKind } from "../workflow";
import type { SettableKind } from "./LinkKinds";
import { linkLook } from "./canvas/linkLook";
import { LinkMenu } from "./canvas/LinkMenu";
import { OutcomeChip, OutputChip, RowsChip } from "./canvas/LinkSigns";
import { infoLinkPath, linkPath } from "./canvas/paths";
import { tip } from "./ui/Tooltip";

export interface LinkEdgeData extends Record<string, unknown> {
  kind: LinkKind;
  when?: string;
  loop?: boolean;
  disabled?: boolean;
  /** During a run: leads to the running action (mockup E8). */
  flow?: boolean;
  /** Result in the run shown (mockup E23d): line form and sign below the symbol; derived: without values. */
  outcome?: LinkOutcome;
  derived?: boolean;
  /** A run from the history that did not have this link (mockup E23d, state history). */
  notInRun?: boolean;
  /** Opens the card of the result (a click on the sign). */
  onOutcome?: () => void;
  cardOpen?: boolean;
  /** Pipelines: records passed over the link in the last run (mockup S25a, state "run"). */
  rows?: number;
  /** The counts come from a data preview (S44): drawn dashed. */
  preview?: boolean;
  /** Pipelines: the target takes lookup data, so the menu offers "Info" (mockup S23b). */
  infoTarget?: boolean;
  /** The link has an error, e.g. an info link to a transform that takes none: drawn red (mockup S23b). */
  invalid?: boolean;
  /** Pipelines: the type of the executor the link leaves; the menu offers its outputs (mockup S56b, state exlink). */
  executor?: string;
  /** The output of an executor on this data link, shown as a label near the target. */
  output?: ExecutorOutput;
  onOutput?: (output: ExecutorOutput) => void;
  /** The link menu is open (mockup E6b). */
  menu?: boolean;
  onOpenMenu?: () => void;
  onCloseMenu?: () => void;
  onKind?: (when: SettableKind) => void;
  onDelete?: () => void;
  /** A step from the palette is over the link and goes between its ends (mockup E22). */
  dropTarget?: boolean;
  /** Types that "Insert step…" offers (mockup E22); missing: no entry. */
  insertable?: Descriptor[];
  onInsert?: (type: string) => void;
}

export type LinkEdgeType = Edge<LinkEdgeData, "link">;

/**
 * A link as a horizontal Bézier curve in the colour of its kind, with its symbol at
 * 35 % of the way from the source, so that crossing links don't hide each other's
 * symbols (decision for mockup E5). Disabled links are dashed and grey. When editable,
 * a click on the symbol opens the link menu (mockup E6b).
 */
export function LinkEdge({ id, sourceX, sourceY, targetX, targetY, data, selected }: EdgeProps<LinkEdgeType>) {
  const { kind, info, color, pipeline, title, symbol, result, no, ne, line } = linkLook(data, !!selected);
  const { path, x, y } = (info ? infoLinkPath : linkPath)(sourceX, sourceY, targetX, targetY);

  return (
    <>
      {data?.dropTarget && (
        // Highlighted while a step is dragged onto it; the link keeps its colour and line (mockup E22).
        <path d={path} data-testid={`drop-link-${id}`} fill="none" stroke="var(--ring)" strokeOpacity={0.35} strokeWidth={12} strokeLinecap="round" />
      )}
      <BaseEdge
        id={id}
        path={path}
        interactionWidth={16}
        className={data?.flow ? "runnel-flow" : undefined}
        style={{ stroke: color, ...line }}
      />
      <EdgeLabelRenderer>
        <span
          {...tip(data?.notInRun ? "Not in this run: the link changed since" : title)}
          data-testid={`link-${id}`}
          data-kind={kind}
          role={data?.onOpenMenu ? "button" : undefined}
          aria-haspopup={data?.onOpenMenu ? "menu" : undefined}
          aria-expanded={data?.onOpenMenu ? !!data.menu : undefined}
          onClick={data?.onOpenMenu}
          aria-label={symbol ? undefined : title}
          className={
            "nodrag nopan pointer-events-auto absolute grid h-5 min-w-5 place-items-center rounded-full text-2xs leading-none font-bold" +
            // A data link has no symbol: an invisible spot to click on, outlined when selected.
            (symbol ? " border-[1.5px] border-current bg-card px-1.25" : "") +
            (info ? " border-dotted" : "") +
            (data?.onOpenMenu ? " cursor-pointer" : "") +
            (selected ? " outline-2 outline-offset-2 outline-node-selected" : "")
          }
          data-run={data?.flow ? "flow" : undefined}
          data-result={result}
          style={{ transform: `translate(-50%, -50%) translate(${x}px, ${y}px)`, color, opacity: no ? 0.6 : ne ? 0.45 : undefined }}
        >
          {symbol}
          {data?.loop ? " ↻" : ""}
        </span>
        {result && data && <OutcomeChip id={id} data={data} result={result} ne={ne} selected={!!selected} x={x} y={y} />}
        {data?.rows !== undefined && (
          <RowsChip id={id} rows={data.rows} preview={data.preview} kind={kind} info={info} x={x} y={y} sourceX={sourceX} sourceY={sourceY} targetX={targetX} targetY={targetY} />
        )}
        {data?.output && <OutputChip id={id} output={data.output} selected={!!selected} {...linkPath(sourceX, sourceY, targetX, targetY, 0.72)} />}
        {data?.menu && <LinkMenu data={data} kind={kind} info={info} pipeline={pipeline} x={x} y={y} />}
      </EdgeLabelRenderer>
    </>
  );
}
