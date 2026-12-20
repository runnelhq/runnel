import type { ReactNode } from "react";
import { tileColor, useCatalog } from "../../catalog";
import { formatDuration } from "../../run";
import type { StepData, Truncation } from "../../stepdata";
import { statusChip } from "../LinkResults";
import { ActionIcon, BackIcon, ChevronIcon } from "../Icons";
import { cutText } from "./data";
import { iconButton, label } from "./styles";

export function Empty(props: { icon: ReactNode; title: string; children?: ReactNode; wide?: boolean }) {
  return (
    <div className="grid min-h-0 flex-1 place-items-center overflow-auto p-4">
      <div className={(props.wide ? "max-w-225" : "max-w-115") + " text-center text-xs text-muted-foreground"}>
        <div className="mb-2 inline-grid size-10 place-items-center rounded-full bg-muted text-muted-foreground">{props.icon}</div>
        <h3 className="mt-0 mb-1 text-sm font-semibold text-foreground">{props.title}</h3>
        {props.children}
      </div>
    </div>
  );
}

export function Head(props: {
  id: string;
  type: string;
  status: string;
  durationMs?: number;
  data?: StepData;
  retries?: number;
  extra?: ReactNode;
  call?: { action: string; type: string };
  runLink: ReactNode;
}) {
  const d = useCatalog("workflow").get(props.type);
  const [text, cls] = statusChip[props.status] ?? statusChip.cancelled;
  const attempts = props.data?.attempts ?? 0;
  const sep = <span className="text-border">|</span>;
  return (
    <div data-testid="data-head" className="flex h-10 shrink-0 items-center gap-2.5 border-b border-border px-3 whitespace-nowrap">
      <span className="grid size-6 shrink-0 place-items-center rounded-sm" style={{ background: d ? tileColor(d) : "var(--rn-kategorie-allgemein)", color: "var(--rn-tiefe-0)" }}>
        <ActionIcon type={props.type} known={!!d} width={14} height={14} />
      </span>
      <span className="flex items-baseline gap-1.5">
        <b className="font-semibold">{props.id}</b>
        <span className="font-mono text-2xs text-muted-foreground">{props.type}</span>
        {props.call && (
          <span data-testid="data-call" className="font-mono text-2xs text-muted-foreground">
            · in <b className="text-foreground">{props.call.action}</b> ({props.call.type})
          </span>
        )}
      </span>
      <span className="flex items-center gap-2 text-xs text-muted-foreground">
        <span data-testid="data-status" className={`inline-flex h-5 items-center rounded-full px-2 text-2xs font-semibold ${cls}`}>
          {text}
        </span>
        {props.status !== "skipped" && props.durationMs !== undefined && (
          <>
            {sep}
            <span>{formatDuration(props.durationMs)}</span>
          </>
        )}
        {attempts > 1 && (
          <>
            {sep}
            <span
              data-testid="data-attempts"
              title={`Attempt 1 of ${Math.max(attempts, props.retries ?? 0)} failed: ${props.data?.attemptErrors?.[0] ?? ""}. Input and output are those of the last attempt.`}
              className="inline-flex items-center gap-1"
            >
              <span className="font-bold text-warning">⚠</span>
              {attempts} of {Math.max(attempts, props.retries ?? 0)} attempts
            </span>
          </>
        )}
        {props.extra && (
          <>
            {sep}
            <span>{props.extra}</span>
          </>
        )}
      </span>
      <span className="flex-1" />
      {props.runLink}
    </div>
  );
}

export function Stepper(props: { what: string; n: number; of: number; onChoose: (n: number) => void }) {
  return (
    <span className="inline-flex items-center gap-1">
      <button type="button" aria-label={`Previous ${props.what.toLowerCase()}`} disabled={props.n <= 1} onClick={() => props.onChoose(props.n - 1)} className={iconButton}>
        <BackIcon width={12} height={12} />
      </button>
      <select
        aria-label={props.what}
        value={props.n}
        onChange={(e) => props.onChoose(Number(e.target.value))}
        className="h-6 rounded-md border border-input bg-background px-2 text-xs text-foreground tabular-nums"
      >
        {Array.from({ length: props.of }, (_, i) => (
          <option key={i} value={i + 1}>
            {props.what} {i + 1} of {props.of}
          </option>
        ))}
      </select>
      <button type="button" aria-label={`Next ${props.what.toLowerCase()}`} disabled={props.n >= props.of} onClick={() => props.onChoose(props.n + 1)} className={iconButton}>
        <ChevronIcon open={false} width={12} height={12} />
      </button>
    </span>
  );
}

/** One mark per entry of forEach: ✔, ✖, or its number dashed when it did not run (at most 30 around the current). */
export function Strip(props: { entries: { index: number; status: string }[]; current?: number; onChoose: (n: number) => void }) {
  const from = Math.max(0, Math.min((props.current ?? 1) - 15, props.entries.length - 30));
  return (
    <div aria-label="Entries" className="flex gap-0.75">
      {props.entries.slice(from, from + 30).map((e) => {
        const ok = e.status === "succeeded" || e.status === "running";
        const err = e.status === "failed";
        const on = e.index === props.current;
        return (
          <button
            key={e.index}
            type="button"
            title={`Entry ${e.index}${ok || err ? "" : " – not run"}`}
            aria-label={`Entry ${e.index}`}
            aria-current={on || undefined}
            onClick={() => props.onChoose(e.index)}
            className={
              "grid h-5 w-5.5 cursor-pointer place-items-center rounded-sm border font-mono text-[10px] font-semibold tabular-nums " +
              (on
                ? "border-node-selected bg-accent text-accent-foreground"
                : err
                  ? "border-transparent bg-danger-soft text-destructive"
                  : ok
                    ? "border-transparent bg-muted text-success"
                    : "border-dashed border-border bg-transparent text-muted-foreground opacity-50")
            }
          >
            {err ? "✖" : ok ? "✔" : e.index}
          </button>
        );
      })}
    </div>
  );
}

export function PaneHead(props: { title: string; sub: ReactNode; children?: ReactNode }) {
  return (
    <div className="flex h-8 shrink-0 items-center gap-2 pr-2 pl-3 whitespace-nowrap">
      <span className={label}>{props.title}</span>
      <span className="truncate text-2xs text-muted-foreground">{props.sub}</span>
      <span className="flex-1" />
      {props.children}
    </div>
  );
}

export function Note(props: { tone: "info" | "warn" | "err"; children: ReactNode; flat?: boolean; className?: string; testId?: string }) {
  const look = { info: ["i", "bg-muted text-muted-foreground", "rounded-full border-[1.5px] border-current text-[10px]"], warn: ["⚠", "bg-warning-soft text-foreground", "text-[13px] text-warning"], err: ["✖", "bg-danger-soft text-foreground", "text-[13px] text-destructive"] }[props.tone];
  return (
    <div
      role={props.tone === "info" ? undefined : "note"}
      data-testid={props.testId}
      className={`grid grid-cols-[18px_1fr] gap-2 px-2.5 py-2 text-2xs leading-normal ${look[1]} ` + (props.flat ? "" : "mx-2.5 my-2 rounded-md") + (props.className ? ` ${props.className}` : "")}
    >
      <span className={`grid size-4 place-items-center font-bold ${look[2]}`}>{look[0]}</span>
      <div>{props.children}</div>
    </div>
  );
}

/** Where the server cut a part: the note above it (mockup E23, state truncated). */
export function CutNote(props: { cuts: Truncation[]; part: string }) {
  if (props.cuts.length === 0) return null;
  const c = props.cuts[0];
  return (
    <Note tone="warn" flat>
      <b className="font-semibold">{props.part} larger than 1 MB – shown up to 1 MB.</b> Kept: {cutText(c)} of <span className="font-mono">{c.path || props.part.toLowerCase()}</span>
      {props.cuts.length > 1 ? ` and ${props.cuts.length - 1} more cut` : ""}. The step itself had the whole value; only what the editor shows is cut.
    </Note>
  );
}
