import { useEffect, type CSSProperties, type ReactNode } from "react";
import { tileColor, useCatalog } from "../catalog";
import { formatDuration } from "../run";
import { kindText, outcomeText, partValue, reasonText, sourceText, type LinkOutcome, type LinkPart, type LinkResult } from "../links";
import { ActionIcon, CloseIcon } from "./Icons";
import { OutcomeSign, linkColors, linkSymbols } from "./LinkKinds";

/** Status of a step as a chip (mockups E23, E23d). */
export const statusChip: Record<string, [string, string]> = {
  succeeded: ["✔ Succeeded", "bg-success-soft text-success"],
  failed: ["✖ Failed", "bg-danger-soft text-destructive"],
  skipped: ["– Skipped", "border border-dashed border-status-skipped bg-muted text-muted-foreground"],
  cancelled: ["■ Cancelled", "bg-muted text-muted-foreground"],
  running: ["Running", "bg-muted text-muted-foreground"],
};
const chip = "inline-flex h-5 shrink-0 items-center gap-1.25 rounded-full px-2 text-2xs font-semibold whitespace-nowrap";
const label = "text-2xs font-semibold tracking-[.06em] text-muted-foreground uppercase";
const textButton = "cursor-pointer border-0 bg-transparent p-0 text-2xs font-medium whitespace-nowrap text-primary underline underline-offset-2";

/** ✔ Followed, ⊘ Not followed, – Not evaluated (mockup E23d). */
export function OutcomePill(props: { result: LinkResult }) {
  const look = {
    followed: "bg-success-soft text-success",
    "not followed": "border border-border bg-muted text-foreground",
    "not evaluated": "border border-dashed border-status-skipped bg-muted text-muted-foreground",
  }[props.result];
  const [sign, text] = outcomeText[props.result];
  return (
    <span data-testid="link-outcome" className={`${chip} ${look}`}>
      {sign === "⊘" ? <OutcomeSign /> : sign} {text}
    </span>
  );
}

export function KindSymbol(props: { kind: string; size?: number }) {
  return (
    <span
      className="inline-grid h-4.5 min-w-4.5 shrink-0 place-items-center rounded-full border-[1.5px] border-current bg-card px-0.75 text-[10px] font-bold"
      style={{ color: linkColors[props.kind as keyof typeof linkColors] }}
    >
      {linkSymbols[props.kind as keyof typeof linkSymbols]}
    </span>
  );
}

const lineStyle: Record<string, [string | undefined, number]> = { followed: [undefined, 1], "not followed": ["7 5", 0.5], "not evaluated": ["1 5", 0.35] };

/** Legend at the bottom right of the canvas once a run has results (mockup E23d, state canvas). */
export function Legend(props: { history: boolean; derived: boolean; onHide: () => void }) {
  const line = (r: LinkResult) => (
    <svg width={26} height={8} viewBox="0 0 26 8" className="overflow-visible">
      <path d="M1,4 L25,4" stroke="var(--link-success)" strokeWidth={2} strokeDasharray={lineStyle[r][0]} strokeLinecap={r === "not evaluated" ? "round" : undefined} opacity={lineStyle[r][1]} />
    </svg>
  );
  const sign = "inline-flex h-4 items-center gap-0.75 rounded-full border bg-card px-1.25 font-mono text-[10px] leading-none font-semibold";
  return (
    <div
      role="note"
      aria-label={props.history ? "Links in this run" : "Links in the last run"}
      className="flex min-h-7.5 flex-wrap items-center justify-end gap-x-3 gap-y-1 rounded-md py-1 border border-border bg-card pr-1.5 pl-2.5 text-2xs whitespace-nowrap text-muted-foreground shadow-sm"
    >
      {/* On a narrow canvas without its title, so that it stays on one line next to the zoom buttons. */}
      <span className={label + " @max-[56rem]:hidden"}>{props.history ? "Links in this run" : "Links in the last run"}</span>
      <span className="inline-flex items-center gap-1.25">{line("followed")}Followed</span>
      <span className="inline-flex items-center gap-1.25">
        {line("not followed")}
        <span className={sign + " border-border"}>
          <OutcomeSign />
        </span>
        Not followed
      </span>
      <span className="inline-flex items-center gap-1.25">
        {line("not evaluated")}
        <span className={sign + " border-dashed border-border"}>–</span>Not evaluated
      </span>
      {!props.derived && (
        <span className="inline-flex items-center gap-1.25">
          <span className={sign + " border-link-expression text-expression"}>true</span>
          <span className={sign + " border-border"}>
            <OutcomeSign value="false" />
          </span>
          Value of <span className="font-mono">when</span>
        </span>
      )}
      <button
        type="button"
        aria-label="Hide the legend"
        title="Hide the legend"
        onClick={props.onHide}
        className="grid size-5 cursor-pointer place-items-center rounded-md border-0 bg-transparent text-muted-foreground hover:bg-muted hover:text-foreground"
      >
        <CloseIcon width={12} height={12} />
      </button>
    </div>
  );
}

/** Why a link with success, failure or always was followed or not (card of a link). */
function statusSentence(o: LinkOutcome): string {
  if (o.reason !== "status") return reasonText(o);
  if (o.continueOnError) return `${o.from} failed, but continueOnError counts it as succeeded`;
  const needs = { success: `${kindText.success} needs ${o.from} to succeed`, failure: `${kindText.failure} needs ${o.from} to fail`, always: `${kindText.always} follows once ${o.from} has finished` }[o.kind as string];
  return `${needs}; ${sourceText(o)}`;
}

/**
 * Card of a link in the run shown (mockup E23d, state link): result, condition with its value, the
 * values of its parts, the source; for a run from the history derived, without values.
 */
export function LinkCard(props: {
  outcome: LinkOutcome;
  /** when as written in the file. */
  when?: string;
  sourceType: string;
  derived: boolean;
  runId: string;
  joinTimeout?: string;
  style: CSSProperties;
  onClose: () => void;
  onShowData?: (id: string) => void;
  onOpenExpression?: () => void;
}) {
  const o = props.outcome;
  const expr = o.kind === "expression";
  const d = useCatalog("workflow").get(props.sourceType);
  useEffect(() => {
    // Esc closes the card only: the link stays selected (React Flow would clear the selection).
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.stopPropagation();
      props.onClose();
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  });
  const sec = "border-b border-border px-3 py-2 last:border-b-0";
  const head = (text: string, right?: ReactNode) => (
    <div className={`${label} mb-1 flex items-center gap-1.5`}>
      {text}
      {right && <span className="ml-auto font-normal tracking-normal normal-case">{right}</span>}
    </div>
  );
  const status = o.source?.status;
  return (
    <div
      role="dialog"
      aria-label={`Link ${o.from} → ${o.to} in the ${props.derived ? "run" : "last run"}`}
      data-testid="link-card"
      className="nodrag nopan absolute z-10 w-105 rounded-lg border border-border bg-popover text-xs text-popover-foreground shadow-md"
      style={props.style}
    >
      <div className="flex h-10 items-center gap-2 border-b border-border pr-1.5 pl-3 whitespace-nowrap">
        {o.result ? (
          <OutcomePill result={o.result} />
        ) : (
          <span className={`${chip} bg-muted text-muted-foreground`}>Not known</span>
        )}
        <KindSymbol kind={o.kind} />
        <span className="font-mono text-2xs">
          {o.from} → {o.to}
        </span>
        <span className="font-mono text-[10px] text-muted-foreground">links[{o.index}]</span>
        <span className="flex-1" />
        <button type="button" aria-label="Close" onClick={props.onClose} className="grid size-6 cursor-pointer place-items-center rounded-md border-0 bg-transparent text-muted-foreground hover:bg-muted">
          <CloseIcon width={13} height={13} />
        </button>
      </div>
      <div className={sec}>
        {head("Condition", <span className="font-mono">when</span>)}
        {expr ? (
          <>
            <div className="flex flex-wrap items-baseline gap-2">
              <code className="rounded-sm bg-expression-soft px-1.5 py-0.5 font-mono text-2xs text-expression">{props.when}</code>
              {!props.derived && o.value !== undefined && <span className="font-mono text-2xs font-semibold">= {String(o.value)}</span>}
            </div>
            {!props.derived && o.when && o.when !== props.when && (
              <div className="mt-1 text-[10px] text-muted-foreground">
                after variables <code className="font-mono text-expression">{o.when}</code>
              </div>
            )}
          </>
        ) : (
          <div className="text-2xs">{statusSentence(o)}</div>
        )}
      </div>
      {expr && (
        <div className={sec} data-testid="link-values">
          {props.derived ? (
            <>
              {head("Values")}
              <div className="text-2xs text-muted-foreground">
                Not kept for this run. The value of a condition and its parts are kept only for the last run started in the editor (like the data of each step).
                {o.result && ` Derived from the status of the steps: ${o.to} ${o.result === "followed" ? "ran" : "was skipped, so the condition was false or could not be evaluated"}.`}
              </div>
            </>
          ) : o.error ? (
            <>
              {head("Values in the last run")}
              <div className="text-2xs">
                <b className="text-destructive">✖ Error</b> <span className="font-mono">{o.error}</span>
              </div>
            </>
          ) : o.reason !== "condition" ? (
            <>
              {head("Values in the last run")}
              <div className="text-2xs text-muted-foreground">Not evaluated: {reasonText(o, props.joinTimeout)}.</div>
            </>
          ) : o.dropped ? (
            <>
              {head("Values in the last run")}
              <div className="text-2xs text-muted-foreground">Not kept: the run reached the limit of 20 MB for data.</div>
            </>
          ) : (
            <>
              {head("Values in the last run", "after variables")}
              <div className="grid grid-cols-[1fr_auto_56px] gap-x-2.5 gap-y-px font-mono text-2xs">
                {(o.parts ?? []).map((p, i) => (
                  <PartRow key={i} part={p} />
                ))}
              </div>
            </>
          )}
        </div>
      )}
      <div className={sec}>
        {head("Source")}
        <div className="flex items-center gap-2">
          <span className="grid size-5.5 shrink-0 place-items-center rounded-sm" style={{ background: d ? tileColor(d) : "var(--rn-kategorie-allgemein)", color: "var(--rn-tiefe-0)" }}>
            <ActionIcon type={props.sourceType} known={!!d} width={13} height={13} />
          </span>
          <b className="font-semibold">{o.from}</b>
          {status && <span className={`${chip} ${(statusChip[status] ?? statusChip.cancelled)[1]}`}>{(statusChip[status] ?? statusChip.cancelled)[0]}</span>}
          {status && status !== "skipped" && <span className="text-2xs text-muted-foreground">after {formatDuration(o.source!.durationMs)}</span>}
        </div>
        {expr && (
          <div className="mt-1 text-2xs text-muted-foreground">
            A condition with an expression is evaluated whatever the result of <span className="font-mono">{o.from}</span>;{" "}
            <span className="font-mono text-expression">result</span> is its result.
          </div>
        )}
      </div>
      <div className="flex h-8.5 items-center gap-3 rounded-b-lg border-t border-border bg-muted px-3 text-2xs">
        {!props.derived && props.onShowData && status && status !== "skipped" && (
          <button type="button" className={textButton} onClick={() => props.onShowData!(o.from)}>
            Show data of {o.from}
          </button>
        )}
        {expr && props.onOpenExpression && (
          <button type="button" className={textButton} onClick={props.onOpenExpression}>
            Open in the expression editor
          </button>
        )}
        <span className="flex-1" />
        <span className="text-muted-foreground">
          Run <span className="font-mono">{props.runId.slice(0, 12)}</span>
        </span>
      </div>
    </div>
  );
}

export function PartRow(props: { part: LinkPart }) {
  const p = props.part;
  const cell = "flex min-h-5 items-center overflow-hidden text-ellipsis whitespace-nowrap";
  const num = p.type === "integer" || p.type === "number";
  return (
    <>
      <span className={`${cell} text-expression ${p.path ? "pl-3.5" : ""}`} title={p.code}>
        {p.path && <span className="text-muted-foreground">└</span>}
        {p.code}
      </span>
      <span className={`${cell} justify-end font-semibold ${num ? "text-expression" : p.error ? "text-destructive" : ""}`} title={p.error}>
        {p.error && "✖ "}
        {partValue(p)}
      </span>
      <span className={`${cell} text-[10px] text-muted-foreground`}>{p.type}</span>
    </>
  );
}

/**
 * A row per incoming link in the tab "Data" (mockup E23d, states skipped and join): ends, kind, result,
 * why, and "Show link", which selects it and opens its card.
 */
export function LinkRow(props: {
  outcome: LinkOutcome;
  started?: boolean;
  join?: boolean;
  joinTimeout?: string;
  /** The link fired after its target was skipped (join allSucceeded, mockup E26). */
  ignored?: boolean;
  /** Room for longer ids at the ends (the box of a step skipped by join allSucceeded, mockup E26). */
  wide?: boolean;
  onShow: (index: number) => void;
}) {
  const o = props.outcome;
  const mono = (t: string) => <span className="font-mono text-foreground">{t}</span>;
  const s = o.source?.status;
  let why: ReactNode = reasonText(o, props.joinTimeout);
  if (o.reason === "status" && s) {
    why = (
      <>
        {mono(o.from)} <span className={s === "failed" ? "text-status-failed" : "text-status-success"}>{s === "failed" ? "✖" : "✔"}</span> {sourceText(o).slice(o.from.length + 1)}
        {o.continueOnError && ", counted as succeeded (continueOnError)"}
        {o.result === "not followed" && ` – the link needs it to ${o.kind === "failure" ? "fail" : "succeed"}`}
      </>
    );
  } else if (o.reason === "condition" && o.value !== undefined) {
    const paths = (o.parts ?? []).filter((p) => p.path);
    why = (
      <>
        condition <span className="font-mono text-foreground">= {String(o.value)}</span>
        {paths.slice(0, 2).map((p, i) => (
          <span key={i}>
            {" · "}
            <code className="font-mono text-[10px] text-expression">{p.code}</code> = {partValue(p)}
          </span>
        ))}
        {paths.length > 2 && ` · ${paths.length - 2} more`}
      </>
    );
  } else if (o.reason === "source skipped") {
    why = (
      <>
        {mono(o.from)} was skipped{props.join ? ", so the link did not count for the join" : ""}
      </>
    );
  }
  return (
    <div
      data-testid="incoming-link"
      data-started={props.started || undefined}
      className={
        (props.wide ? "grid-cols-[216px_18px_196px_1fr_auto] " : "grid-cols-[112px_18px_210px_1fr_auto] ") +
        "grid min-h-7 items-center gap-x-2 text-left text-2xs [&+&]:border-t [&+&]:border-border " +
        (props.started ? "-mx-3 bg-accent px-3 text-accent-foreground" : "")
      }
    >
      <span className="truncate font-mono font-medium text-foreground">
        {o.from} → {o.to}
      </span>
      <KindSymbol kind={o.kind} />
      <span className="flex items-center gap-1 whitespace-nowrap">
        {kindText[o.kind]} · {o.result ? <OutcomePill result={o.result} /> : "not known"}
      </span>
      <span className="min-w-0 text-muted-foreground">
        {why}
        {props.started && " · started this step"}
        {props.ignored && " – after the step was skipped, so it was ignored"}
      </span>
      <button type="button" title="Select the link on the canvas" onClick={() => props.onShow(o.index)} className="h-5.5 cursor-pointer rounded-md border-0 bg-transparent px-1.75 text-2xs font-medium text-muted-foreground hover:bg-muted hover:text-foreground">
        Show link
      </button>
    </div>
  );
}
