import { useEffect, useEffectEvent, useState, type ReactNode } from "react";
import { tileColor, useCatalog } from "../catalog";
import { allSucceededSkip, formatDuration, type RunView } from "../run";
import { effectiveJoin, JoinChip, JoinSymbol, joinTip } from "../join";
import { callParam, fetchStep, joinPath, keyPath, plural, typeOf, type CallRef, type StepData, type StepSummary, type Truncation } from "../stepdata";
import type { Workflow } from "../workflow";
import type { LinkOutcome, LinkResults } from "../links";
import { LinkRow, statusChip } from "./LinkResults";
import { ago } from "./SecretField";
import { ActionIcon, BackIcon, BracesIcon, ChevronIcon, CompositeIcon, CopyIcon, ExternalIcon, HistoryIcon, LockIcon, PlayIcon } from "./Icons";
import { ColumnSplit } from "./Splitter";

/** The steps with data of a run; steps is null when the server keeps none for it. */
export interface StepsState {
  runId: string;
  steps: StepSummary[] | null;
  /** The results of the links (E23d); null when the server keeps none. */
  links?: LinkOutcome[] | null;
}

const label = "text-2xs font-semibold tracking-[.06em] text-muted-foreground uppercase";
const smallButton =
  "inline-flex h-5.5 cursor-pointer items-center gap-1 rounded-md border border-input bg-background px-1.75 text-2xs font-medium whitespace-nowrap text-foreground hover:bg-muted disabled:cursor-default disabled:opacity-50";
const iconButton = "inline-grid size-6 cursor-pointer place-items-center rounded-md border border-input bg-background text-foreground disabled:opacity-40";
const segment =
  "cursor-pointer rounded-sm border-0 bg-transparent px-1.75 py-px text-2xs whitespace-nowrap text-muted-foreground aria-pressed:bg-background aria-pressed:text-foreground aria-pressed:shadow-sm";
const copy = (text: string) => void navigator.clipboard?.writeText(text);
const viewKey = "runnel.data.view";
type View = "tree" | "table" | "json";


/**
 * The tab "Data" below the canvas (mockup design/mockups/e23-step-data.html): for the step chosen on the canvas,
 * what reached it in the last run started in the editor (Input) and what it returned (Output as tree, table or
 * JSON), with the path of a value for expressions, its log lines, the entries of forEach and the runs of a loop.
 */
export function DataPanel(props: {
  workflow: Workflow;
  run: RunView | null;
  steps: StepsState | null;
  links?: LinkResults | null;
  /** Selects a link on the canvas and opens the card of its result. */
  onShowLink?: (index: number) => void;
  actionId: string | null;
  onSelect: (id: string) => void;
  onRun: () => void;
  onShowInLog: (id: string) => void;
  onOpenRuns: () => void;
  /** settings.defaultJoin of project.yaml, the join of steps without one (mockup E26). */
  defaultJoin?: string;
  /** The steps are those inside a call of a composite action (mockup E44a, state inner): the call and its step. */
  call?: { chain: CallRef[]; action: string; type: string };
  /** Opens the file of a composite action with the call shown (mockup E44a, state inner). */
  onOpenCall?: (actionId: string, type: string, run: number, entry: number) => void;
}) {
  const { run, actionId, steps } = props;
  const chain = props.call?.chain;
  const summary = steps?.steps?.find((s) => s.actionId === actionId);
  const [pos, setPos] = useState<{ key: string; run?: number; entry?: number }>({ key: "" });
  const posKey = `${run?.id}|${callParam(chain ?? [])}|${actionId}`;
  const at = pos.key === posKey ? pos : { key: posKey };
  const choose = (p: { run?: number; entry?: number }) => setPos({ ...at, ...p, key: posKey });
  // entry 0: "All entries" chosen; undefined: not chosen yet.
  const entryNo = at.entry || undefined;
  const base = useStep(summary && run ? run.id : null, actionId, at.run, undefined, chain);
  const entry = useStep(summary && run && entryNo ? run.id : null, actionId, at.run, entryNo, chain);
  // A failed entry of forEach is shown at once (mockup E23, state failed).
  const failedEntry = base?.entries?.find((e) => e.status === "failed")?.index;
  const showFailed = useEffectEvent(() => failedEntry && at.entry === undefined && base?.actionId === actionId && base.runId === run?.id && setPos({ ...at, entry: failedEntry }));
  useEffect(() => void showFailed(), [failedEntry, base, actionId]);

  const box = (content: ReactNode) => (
    <div data-testid="data" className="flex min-h-0 flex-1 flex-col border-t border-border">
      {content}
    </div>
  );
  if (!run) {
    return box(
      <Empty icon={<BracesIcon width={20} height={20} />} title="No run yet">
        <p className="mt-0 mb-2.5">
          Run the workflow (F5) to see the data of each step: what reached it and what it returned. Select a step on the canvas to show its data here.
        </p>
        <button type="button" onClick={props.onRun} className={smallButton.replace("h-5.5", "h-7") + " px-2.5 text-xs"}>
          <PlayIcon width={13} height={13} className="text-status-success" />
          Run <kbd className="font-mono text-[10px] opacity-75">F5</kbd>
        </button>
      </Empty>,
    );
  }
  if (run.status === "running") return box(<Empty icon={<BracesIcon width={20} height={20} />} title="The run has not ended yet">The data of each step shows here when it has ended.</Empty>);
  if (!actionId) return box(<Empty icon={<BracesIcon width={20} height={20} />} title="No step selected">Select a step on the canvas to show its data here.</Empty>);
  const type = props.workflow.actions?.find((a) => a.id === actionId)?.type ?? "";
  const act = run.actions[actionId];
  const runLink = (
    <span className="inline-flex items-center gap-1 text-2xs text-muted-foreground">
      Run
      <button type="button" title="Open this run in Runs" onClick={props.onOpenRuns} className="cursor-pointer border-0 bg-transparent p-0 font-mono text-2xs text-primary underline underline-offset-2">
        {run.id.slice(0, 12)}
      </button>
      {[run.environment, run.history?.trigger, ago(new Date(run.started).toISOString())].filter(Boolean).map((t) => ` · ${t}`)}
      <ExternalIcon width={11} height={11} />
    </span>
  );
  const headOf = (status: string, durationMs: number | undefined, extra?: ReactNode, d?: StepData, open?: ReactNode) => (
    <Head
      id={actionId}
      type={type}
      status={status}
      durationMs={durationMs}
      data={d}
      retries={props.workflow.actions?.find((a) => a.id === actionId)?.retry?.attempts}
      extra={extra}
      call={props.call}
      runLink={
        <>
          {open}
          {runLink}
        </>
      }
    />
  );
  const ran = (steps?.steps ?? []).filter((s) => s.status !== "skipped").map((s) => s.actionId);
  // The incoming and outgoing links of the step with their results (mockup E23d).
  const action = props.workflow.actions?.find((a) => a.id === actionId);
  const outcomes = [...(props.links?.links.values() ?? [])].filter((o) => !o.disabled);
  const incoming = outcomes.filter((o) => o.to === actionId);
  const row = (o: LinkOutcome, started?: boolean) => (
    <LinkRow key={o.index} outcome={o} started={started} join={incoming.length > 1} joinTimeout={action?.joinTimeout} onShow={(i) => props.onShowLink?.(i)} />
  );

  if (steps?.runId === run.id && steps.steps === null) {
    return box(
      <>
        {headOf(act?.status ?? "succeeded", act?.durationMs)}
        <Empty icon={<HistoryIcon width={20} height={20} />} title="No data kept for this run">
          <p className="mt-0 mb-2.5">
            The data of each step is kept only for the last run started in the editor, until the next run or a restart of the server. Runs in the history keep status, duration,
            error and log.
          </p>
          <button type="button" onClick={() => props.onShowInLog(actionId)} className={smallButton}>
            <ExternalIcon width={12} height={12} />
            Show in Log
          </button>
        </Empty>
      </>,
    );
  }
  if (act?.status === "skipped" || summary?.status === "skipped") {
    const outgoing = outcomes.filter((o) => o.from === actionId);
    const others = outgoing.flatMap((o) => outcomes.filter((x) => x.to === o.to && x.from !== actionId && x.result === "followed"));
    // Skipped by join allSucceeded (mockup E26): the reason of the engine; for runs from the history,
    // which keep no reason, the join and a link that was not followed tell it.
    const notAll = act?.reason
      ? act.reason === allSucceededSkip
      : effectiveJoin(action?.join, props.defaultJoin) === "allSucceeded" && incoming.some((o) => o.result === "not followed" || o.result === "not evaluated");
    // A link whose source ended after the step was skipped fired too late (by the times of the run).
    const late = (o: LinkOutcome) => o.result === "followed" && act?.finished !== undefined && (run.actions[o.from]?.finished ?? 0) > act.finished;
    const hint = "To start it when some links are not followed, set Join to All.";
    return box(
      <>
        {headOf("skipped", undefined)}
        <Empty icon="–" title={notAll ? "Not run: an incoming link was not followed" : "Not run: no incoming link was followed"} wide>
          {notAll ? (
            <p className="mt-0 mb-1">
              With <JoinChip mode="allSucceeded" /> the step starts only when every incoming link is followed. It was skipped as soon as one was not:
            </p>
          ) : (
            <p className="mt-0 mb-1">A step runs when one of its incoming links is followed. In this run:</p>
          )}
          <div className="mt-1 mb-3 rounded-md border border-border bg-card px-3 py-0.5">
            {notAll
              ? [...incoming]
                  .sort((a, b) => Number(a.result === "followed") - Number(b.result === "followed"))
                  .map((o) => <LinkRow key={o.index} outcome={o} wide ignored={late(o)} join joinTimeout={action?.joinTimeout} onShow={(i) => props.onShowLink?.(i)} />)
              : incoming.map((o) => row(o))}
          </div>
          {notAll && outgoing.length === 0 && <p className="mt-0 mb-2.5">{hint}</p>}
          {outgoing.length > 0 && (
            <p className="mt-0 mb-2.5">
              {outgoing.length === 1 ? "Its outgoing link " : "Its outgoing links "}
              {outgoing.map((o, i) => (
                <span key={o.index}>
                  {i > 0 && ", "}
                  <span className="font-mono">
                    {o.from} → {o.to}
                  </span>
                </span>
              ))}{" "}
              {outgoing.length === 1 ? "was" : "were"} therefore not evaluated (–)
              {others.map((x) => (
                <span key={x.index}>
                  ; <span className="font-mono">{x.to}</span> still ran through{" "}
                  <span className="font-mono">
                    {x.from} → {x.to}
                  </span>
                </span>
              ))}
              .{notAll && ` ${hint}`}
            </p>
          )}
          <p className="m-0">
            Without a run there is no input or output.
            {ran.length > 0 && " Data shows the steps that ran: "}
            {ran.map((id, i) => (
              <span key={id}>
                {i > 0 && ", "}
                <button type="button" onClick={() => props.onSelect(id)} className="cursor-pointer border-0 bg-transparent p-0 text-xs text-primary underline underline-offset-2">
                  {id}
                </button>
              </span>
            ))}
            {ran.length > 0 && "."}
          </p>
        </Empty>
      </>,
    );
  }
  if (!summary) {
    return box(
      <>
        {headOf(act?.status ?? "skipped", act?.durationMs)}
        <Empty icon={<BracesIcon width={20} height={20} />} title={steps ? "No data for this step" : "Loading…"}>
          {steps ? "The step has no data in this run." : null}
        </Empty>
      </>,
    );
  }
  if (!base || base.actionId !== actionId) return box(<Empty icon={<BracesIcon width={20} height={20} />} title="Loading…" />);

  const shown = entryNo && entry?.entry === entryNo ? entry : entryNo ? null : base;
  const entries = base.entries ?? [];
  const count = (s: string) => entries.filter((e) => e.status === s).length;
  const notRun = entries.filter((e) => e.status === "skipped" || e.status === "cancelled").map((e) => e.index);
  const extra = entries.length > 0 && (base.status === "failed" && failedEntry ? `entry ${failedEntry} of ${entries.length} failed` : `for each · ${plural(entries.length, "entry", "entries")}`);
  const resultBase = keyPath("results", actionId);
  const outBase = entryNo ? `${resultBase}.output.items[${entryNo - 1}]` : `${resultBase}.output`;
  const failed = shown && (shown.entryStatus ?? shown.status) === "failed" && !!shown.error;
  const lines = run.log.filter((l) => {
    if (l.actionId !== actionId) return false;
    const m = l.message.match(/^\[(\d+)\/\d+\]/);
    return !entryNo || !m || Number(m[1]) === entryNo;
  });
  // A step with several incoming links (or a loop link) names the link that started it (mockup E23d, state join).
  const by = base.startedBy !== undefined ? props.links?.links.get(base.startedBy) : undefined;
  // A composite action of the project: its steps with the data of this execution or entry (mockup E44a, state inner).
  const openCall = summary.calls && props.onOpenCall && type.startsWith("project.") && (
    <button
      type="button"
      title="Open the composite action with the data of its steps in this run"
      onClick={() => props.onOpenCall!(actionId, type, base.run, entryNo ?? (entries.length > 0 ? (failedEntry ?? 1) : 0))}
      className={smallButton}
    >
      <CompositeIcon width={12} height={12} />
      Open definition
    </button>
  );
  const byText = by && `${by.from} → ${by.to}`;
  const joined = incoming.length > 1 || incoming.some((o) => o.loop);
  const join = effectiveJoin(action?.join, props.defaultJoin);
  return box(
    <>
      {headOf(base.status, base.durationMs, [extra, byText && `started by ${byText}`].filter(Boolean).join(" · ") || undefined, shown ?? base, openCall)}
      {joined && (
        <div data-testid="incoming-links" className="shrink-0 border-b border-border px-3 pt-1.5 pb-2">
          <div className="flex h-5.5 items-center gap-2 text-2xs text-muted-foreground">
            <span className={label}>Incoming links</span>
            <span className="inline-flex items-baseline font-mono text-foreground">
              <JoinSymbol mode={join} className="mr-1 text-[11px]" />
              join: {join}
            </span>
            <span>– {joinText[join] ?? ""}</span>
          </div>
          {[...incoming].sort((a, b) => Number(b === by) - Number(a === by)).map((o) => row(o, o === by))}
          {by && (
            <div className="mt-1 text-2xs text-muted-foreground">
              In <span className="font-mono">with:</span> of <span className="font-mono">{actionId}</span>, <span className="font-mono text-expression">result</span> is the result of{" "}
              <span className="font-mono">{by.from}</span>, the step whose link started it.
            </div>
          )}
        </div>
      )}
      {(entries.length > 0 || base.runs > 1) && (
        <div className="flex h-9 shrink-0 items-center gap-2.5 border-b border-border px-3 text-xs whitespace-nowrap text-muted-foreground">
          {base.runs > 1 && <Stepper what="Run" n={base.run} of={base.runs} onChoose={(r) => choose({ run: r, entry: undefined })} />}
          {entries.length > 0 && (
            <>
              <div role="group" aria-label="Show" className="inline-flex gap-0.5 rounded-md border border-border bg-muted p-0.5">
                <button type="button" aria-pressed={!entryNo} onClick={() => choose({ entry: 0 })} className={segment}>
                  All entries
                </button>
                <button type="button" aria-pressed={!!entryNo} onClick={() => choose({ entry: entryNo ?? failedEntry ?? 1 })} className={segment}>
                  Entry
                </button>
              </div>
              {entryNo && <Stepper what="Entry" n={entryNo} of={entries.length} onChoose={(e) => choose({ entry: e })} />}
              <Strip entries={entries} current={entryNo} onChoose={(e) => choose({ entry: e })} />
              <span className="flex-1" />
              <span data-testid="entries-summary">
                {[`${count("succeeded")} succeeded`, count("failed") > 0 && `${count("failed")} failed`, notRun.length > 0 && `${notRun.length} not run`].filter(Boolean).join(" · ")}
              </span>
            </>
          )}
        </div>
      )}
      {!shown ? (
        <Empty icon={<BracesIcon width={20} height={20} />} title="Loading…" />
      ) : (
        <ColumnSplit storageKey="runnel.layout.dataSplit" defaultWidth={340} className="min-h-0 flex-1">
          <InputPane key={`${actionId}|${entryNo}`} data={shown} entryMode={!!entryNo} environment={run.environment} forEach={entries.length > 0} />
          <div className="flex min-h-0 min-w-0 flex-col border-l border-border">
            {failed ? (
              <ErrorPane id={actionId} data={shown} entry={entryNo} notRun={notRun} />
            ) : (
              <OutputPane key={outBase} data={shown} base={outBase} entryMode={!!entryNo} />
            )}
          </div>
        </ColumnSplit>
      )}
      <StepLog key={`${actionId}|${entryNo}|${!!failed}`} lines={lines} open={!!failed} entry={entryNo} onShowInLog={() => props.onShowInLog(actionId)} />
    </>,
  );
}

const joinText: Record<string, string> = {
  all: "starts once no incoming link is pending and at least one was followed",
  allSucceeded: joinTip.allSucceeded,
  first: "starts on the first followed link",
  each: "runs once per followed link",
};

/** Loads the data of an execution or entry of a step; the last one stays while the next loads. */
function useStep(runId: string | null, action: string | null, run?: number, entry?: number, chain?: CallRef[]): StepData | null {
  const [data, setData] = useState<StepData | null>(null);
  // The chain as text: a new array with the same calls loads nothing again.
  const call = callParam(chain ?? []);
  const calls = useEffectEvent(() => chain);
  useEffect(() => {
    if (!runId || !action) return setData(null);
    let live = true;
    fetchStep(runId, action, run, entry, calls()).then(
      (d) => live && setData(d),
      () => live && setData(null),
    );
    return () => {
      live = false;
    };
  }, [runId, action, run, entry, call]);
  return data;
}

function Empty(props: { icon: ReactNode; title: string; children?: ReactNode; wide?: boolean }) {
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

function Head(props: {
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
function Strip(props: { entries: { index: number; status: string }[]; current?: number; onChoose: (n: number) => void }) {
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

const cutText = (c: Truncation) => `the first ${c.kept.toLocaleString("en-US")} of ${plural(c.length, c.kind === "list" ? "entry" : c.kind === "object" ? "key" : "byte", c.kind === "list" ? "entries" : undefined)}`;

/** Where the server cut a part: the note above it (mockup E23, state truncated). */
function CutNote(props: { cuts: Truncation[]; part: string }) {
  if (props.cuts.length === 0) return null;
  const c = props.cuts[0];
  return (
    <Note tone="warn" flat>
      <b className="font-semibold">{props.part} larger than 1 MB – shown up to 1 MB.</b> Kept: {cutText(c)} of <span className="font-mono">{c.path || props.part.toLowerCase()}</span>
      {props.cuts.length > 1 ? ` and ${props.cuts.length - 1} more cut` : ""}. The step itself had the whole value; only what the editor shows is cut.
    </Note>
  );
}

// ---------- Input ----------

interface InputContext {
  sources: Record<string, string>;
  secrets: Set<string>;
  cuts: Truncation[];
}

function InputPane(props: { data: StepData; entryMode: boolean; environment: string; forEach: boolean }) {
  const { data } = props;
  const schema = useCatalog("workflow").get(data.type)?.schema?.properties ?? {};
  const [defaults, setDefaults] = useState(false);
  const [connOpen, setConnOpen] = useState(false);
  const [rowOpen, setRowOpen] = useState(false);
  const order = Object.keys(schema);
  const input = data.input ?? {};
  const keys = Object.keys(input).sort((a, b) => (order.indexOf(a) + 1 || 999) - (order.indexOf(b) + 1 || 999));
  const unset = Object.entries(schema).filter(([k, s]) => s.default !== undefined && !(k in input));
  const ctx: InputContext = { sources: data.inputSources ?? {}, secrets: new Set(data.secrets), cuts: (data.truncated ?? []).filter((c) => c.part === "input") };
  const c = data.connection;
  const row = data.row;
  return (
    <div className="flex min-h-0 min-w-0 flex-col">
      <PaneHead title="Input" sub={<><span className="font-mono">with:</span> as it reached the step</>}>
        {unset.length > 0 && data.input && (
          <button type="button" title="Also show fields with their default value" onClick={() => setDefaults(!defaults)} className={smallButton + " border-transparent bg-transparent text-muted-foreground"}>
            {defaults ? "Hide defaults" : `+ ${plural(unset.length, "default")}`}
          </button>
        )}
      </PaneHead>
      <div data-testid="data-input" className="min-h-0 flex-1 overflow-auto border-t border-border">
        <CutNote cuts={ctx.cuts} part="Input" />
        {row !== undefined && (
          <>
            <Group open={rowOpen} onToggle={() => setRowOpen(!rowOpen)} right={typeof row === "object" && row ? plural(Object.keys(row).length, "key") : typeOf(row)}>
              row <span className="truncate font-mono font-medium text-foreground">{preview(row)}</span>
            </Group>
            {rowOpen && row && typeof row === "object" && <InputEntries obj={row as Record<string, unknown>} path="row" depth={1} ctx={{ sources: {}, secrets: new Set(), cuts: [] }} />}
          </>
        )}
        {!data.input && (
          <p className="m-0 px-3 py-2 text-2xs text-muted-foreground">
            {props.forEach && !props.entryMode ? "Each entry has an input of its own: choose Entry to see it." : data.dropped ? "Not kept: the run reached its limit of 20 MB." : "No input."}
          </p>
        )}
        {keys.map((k) => (
          <div key={k}>
            <InputEntry name={k} value={input[k]} path={keyPath("", k)} depth={0} ctx={ctx} />
            {k === "connection" && c && (
              <>
                <Group open={connOpen} onToggle={() => setConnOpen(!connOpen)} right={`${c.type} · as resolved for ${props.environment || "the run"}`}>
                  Connection <span className="font-mono font-medium text-foreground">{c.name}</span>
                </Group>
                {connOpen && <InputEntries obj={c.with} path="" depth={1} ctx={{ sources: {}, secrets: new Set(c.secrets), cuts: [] }} />}
              </>
            )}
          </div>
        ))}
        {defaults && unset.map(([k, s]) => <InputEntry key={k} name={k} value={s.default} path={k} depth={0} ctx={ctx} isDefault />)}
      </div>
    </div>
  );
}

function preview(v: unknown): string {
  if (!v || typeof v !== "object") return JSON.stringify(v) ?? "";
  const [k, x] = Object.entries(v)[0] ?? [];
  return k === undefined ? "{ }" : `{ ${k}: ${typeof x === "object" && x !== null ? "…" : JSON.stringify(x)}, … }`;
}

function Group(props: { open: boolean; onToggle: () => void; right: string; children: ReactNode }) {
  return (
    <button
      type="button"
      aria-expanded={props.open}
      onClick={props.onToggle}
      className="flex h-6.5 w-full cursor-pointer items-center gap-1.5 border-0 border-b border-border bg-muted px-3 text-left text-2xs font-semibold text-muted-foreground"
    >
      <ChevronIcon open={props.open} width={11} height={11} className="shrink-0" />
      {props.children}
      <span className="ml-auto shrink-0 font-normal">{props.right}</span>
    </button>
  );
}

function InputEntries(props: { obj: Record<string, unknown> | unknown[]; path: string; depth: number; ctx: InputContext }) {
  const list = Array.isArray(props.obj) ? props.obj.map((v, i) => [i, v] as const) : Object.entries(props.obj);
  return list.map(([k, v]) => <InputEntry key={k} name={typeof k === "number" ? `[${k}]` : k} value={v} path={keyPath(props.path, k)} depth={props.depth} ctx={props.ctx} />);
}

function InputEntry(props: { name: string; value: unknown; path: string; depth: number; ctx: InputContext; isDefault?: boolean }) {
  const { value, ctx, path } = props;
  const [open, setOpen] = useState(true);
  const secret = ctx.secrets.has(path);
  const t = typeOf(value);
  const group = !secret && (t === "object" || t === "list");
  const src = ctx.sources[path];
  const size = group ? (t === "list" ? plural((value as unknown[]).length, "entry", "entries") : plural(Object.keys(value as object).length, "key")) : "";
  return (
    <>
      <div data-testid={`input-${path}`} className="grid grid-cols-[112px_1fr] gap-2 border-b border-border px-3 py-1 text-2xs">
        <span title={props.name} className={"truncate pt-px font-mono " + (props.depth > 0 ? "text-muted-foreground" : "font-medium")} style={{ paddingLeft: props.depth * 12 }}>
          {props.depth > 0 ? "└ " : ""}
          {props.name}
        </span>
        <span className="min-w-0 font-mono [overflow-wrap:anywhere]">
          {secret ? (
            <span className="inline-flex items-center gap-1.25" title="The value never leaves the server">
              <LockIcon width={12} height={12} className="text-muted-foreground" />
              <span className="tracking-[.1em]">***</span>
              {typeof value === "string" && value.includes("${") && <span className="text-[10px] text-expression">{value}</span>}
            </span>
          ) : group ? (
            <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className="inline-flex cursor-pointer items-center gap-1 border-0 bg-transparent p-0 font-sans text-2xs text-muted-foreground">
              {size}
              <ChevronIcon open={open} width={10} height={10} />
            </button>
          ) : t === "string" ? (
            <LongText text={value as string} cut={ctx.cuts.find((c) => c.path === path)} />
          ) : (
            <span className={t === "null" ? "font-sans text-muted-foreground italic" : "text-expression"}>{String(value ?? "null")}</span>
          )}
          {props.isDefault && <span className="ml-1.5 font-sans text-muted-foreground">default</span>}
          {src && (
            <span title={src} className="mt-px block truncate text-[10px] whitespace-nowrap text-expression">
              <span className="font-sans text-muted-foreground">from </span>
              {src}
            </span>
          )}
        </span>
      </div>
      {group && open && <InputEntries obj={value as Record<string, unknown>} path={path} depth={props.depth + 1} ctx={ctx} />}
    </>
  );
}

/** A text of the input; more than 3 lines or 300 characters are cut with "Show all". */
function LongText(props: { text: string; cut?: Truncation }) {
  const [all, setAll] = useState(false);
  const lines = props.text.replace(/\n$/, "").split("\n").length;
  const long = lines > 3 || props.text.length > 300;
  if (lines > 1 && !long) return <span className="block whitespace-pre-wrap">{props.text.replace(/\n$/, "")}</span>;
  if (!long) return <span>"{props.text}"</span>;
  return (
    <>
      <span className={"block whitespace-pre-wrap " + (all ? "" : "max-h-12 overflow-hidden")}>{props.text}</span>
      <span className="mt-0.5 inline-flex gap-1 font-sans text-[10px] text-muted-foreground">
        {props.text.length > 300 ? plural(props.text.length, "character") : plural(lines, "line")}
        {props.cut && ` · ${cutText(props.cut)} kept`} ·
        <button type="button" onClick={() => setAll(!all)} className="cursor-pointer border-0 bg-transparent p-0 text-[10px] font-medium text-primary underline underline-offset-2">
          {all ? "Show less" : "Show all"}
        </button>
      </span>
    </>
  );
}

// ---------- Output ----------

function OutputPane(props: { data: StepData; base: string; entryMode: boolean }) {
  const { data } = props;
  const [view, setView] = useState<View>(() => {
    try {
      const v = localStorage.getItem(viewKey);
      return v === "table" || v === "json" ? v : "tree";
    } catch {
      return "tree";
    }
  });
  const [path, setPath] = useState<string | null>(null);
  const choose = (v: View) => {
    setView(v);
    try {
      localStorage.setItem(viewKey, v);
    } catch {
      // only a convenience
    }
  };
  // An entry of forEach as in results.<id>.output.items[i] (KONZEPT 12.1).
  const value = props.entryMode ? { row: data.row, success: data.entryStatus === "succeeded", output: data.output ?? null, error: data.error ?? "" } : data.output;
  const cuts = (data.truncated ?? []).filter((c) => c.part === "output");
  const table = view === "table" ? findTable(value) : null;
  const sub = (
    <>
      <span className="font-mono">result.output</span>
      {props.entryMode && ` › entry ${data.entry}`}
      {table && (
        <>
          {" › "}
          <span className="font-mono">{table.rel || "output"}</span> · {plural(table.list.length, "entry", "entries")} · {plural(table.columns.length, "column")}
        </>
      )}
    </>
  );
  const select = (rel: string) => setPath(joinPath(props.base, rel));
  return (
    <>
      <PaneHead title="Output" sub={sub}>
        <div role="group" aria-label="View" className="inline-flex gap-0.5 rounded-md border border-border bg-muted p-0.5">
          {(["tree", "table", "json"] as const).map((v) => (
            <button key={v} type="button" aria-pressed={view === v} onClick={() => choose(v)} className={segment}>
              {v === "json" ? "JSON" : v[0].toUpperCase() + v.slice(1)}
            </button>
          ))}
        </div>
        <button type="button" title="Copy the output as JSON" onClick={() => copy(JSON.stringify(value ?? null, null, 2))} className={smallButton}>
          <CopyIcon width={12} height={12} />
          Copy
        </button>
      </PaneHead>
      <CutNote cuts={cuts} part="Output" />
      {data.dropped && (
        <Note tone="warn" flat>
          <b className="font-semibold">Not kept:</b> the run reached its limit of 20 MB for the data of its steps; this step keeps only status, attempts and error.
        </Note>
      )}
      <div data-testid="data-output" className="min-h-0 flex-1 overflow-auto border-t border-border">
        {value === undefined || value === null ? (
          <p className="m-0 px-3 py-2 text-2xs text-muted-foreground">No output.</p>
        ) : view === "json" ? (
          <JSONView value={value} />
        ) : view === "table" ? (
          table ? (
            <Table table={table} selected={path} base={props.base} onSelect={select} />
          ) : (
            <p className="m-0 px-3 py-2 text-2xs text-muted-foreground">Table shows a list of objects; this output has none.</p>
          )
        ) : (
          <Tree value={value} cuts={cuts} selected={path} base={props.base} onSelect={select} open={props.entryMode ? ["output"] : []} />
        )}
      </div>
      <div className="flex h-8 shrink-0 items-center gap-1.5 border-t border-border bg-muted pr-2 pl-3 text-2xs whitespace-nowrap text-muted-foreground">
        <span>Path</span>
        {path ? (
          <span data-testid="data-path" title={path} className="min-w-0 truncate rounded-sm bg-expression-soft px-1.5 py-px font-mono text-expression">
            {path}
          </span>
        ) : (
          <span className="truncate">Click a value to show its path for expressions</span>
        )}
        <span className="flex-1" />
        <button type="button" disabled={!path} onClick={() => path && copy(path)} className={smallButton}>
          <CopyIcon width={12} height={12} />
          Copy path
        </button>
        <button type="button" disabled={!path} title="Copy as {{ … }} to paste into a field" onClick={() => path && copy(`{{ ${path} }}`)} className={smallButton}>
          {"{{ }}"}
        </button>
      </div>
    </>
  );
}

/**
 * A value as tree (tab "Data", E23); also the test data and the result of "Try it" (E25b), there
 * with the values the expression reads marked (used) and ⚠ at data the run cut (cutSign).
 */
export function Tree(props: {
  value: unknown;
  cuts: Truncation[];
  selected: string | null;
  base: string;
  onSelect: (rel: string) => void;
  open: string[];
  label?: string;
  used?: Set<string>;
  cutSign?: boolean;
}) {
  const [open, setOpen] = useState(() => new Set(props.open));
  // Paths to open that come later (the values an expression reads) are opened as well.
  const opened = props.open.join("\n");
  useEffect(() => {
    if (opened) setOpen((o) => new Set([...o, ...opened.split("\n")]));
  }, [opened]);
  const [more, setMore] = useState<Record<string, number>>({});
  const cutAt = (rel: string) => props.cuts.find((c) => (c.path ?? "") === rel);
  const toggle = (rel: string) => setOpen((o) => new Set(o.has(rel) ? [...o].filter((x) => x !== rel) : [...o, rel]));
  const rows: ReactNode[] = [];
  const row = (key: string | number, v: unknown, rel: string, depth: number) => {
    const t = typeOf(v);
    const container = t === "list" || t === "object";
    const isOpen = open.has(rel);
    const cut = cutAt(rel);
    const full = joinPath(props.base, rel);
    const n = container ? Object.keys(v as object).length : 0;
    const used = props.used?.has(full);
    rows.push(
      <div
        key={rel}
        data-used={used || undefined}
        role="treeitem"
        aria-expanded={container ? isOpen : undefined}
        aria-selected={props.selected === full}
        title={full}
        onClick={() => {
          props.onSelect(rel);
          if (container) toggle(rel);
        }}
        className="relative grid min-h-6 cursor-pointer grid-cols-[minmax(150px,210px)_64px_1fr] items-center pr-2.5 pl-1 font-mono text-2xs whitespace-nowrap hover:bg-muted aria-selected:bg-accent aria-selected:text-accent-foreground"
      >
        {used && <span aria-hidden="true" className="absolute top-1 bottom-1 left-0 w-0.5 rounded-sm bg-expression" />}
        <span className={"flex items-center gap-0.5 overflow-hidden" + (used ? " text-expression" : "")}>
          <span className="shrink-0" style={{ width: depth * 14 }} />
          <span className="inline-grid w-3.5 shrink-0 place-items-center text-muted-foreground">{container && <ChevronIcon open={isOpen} width={11} height={11} />}</span>
          {typeof key === "number" ? <span className="text-muted-foreground">[{key}]</span> : key}
        </span>
        <span className="text-[10px] text-muted-foreground">{t}</span>
        <span className={"truncate " + (container || t === "null" ? "font-sans text-muted-foreground italic" : t === "string" ? "" : "text-expression")}>
          {cut && props.cutSign && <span className="mr-0.75 font-bold text-warning not-italic">⚠</span>}
          {v === "***" ? (
            <span className="inline-flex items-center gap-1.25" title="Secrets show as ***">
              <LockIcon width={12} height={12} className="text-muted-foreground" />
              ***
            </span>
          ) : t === "list"
            ? plural(cut ? cut.length : n, "entry", "entries") + (cut ? ` · first ${cut.kept.toLocaleString("en-US")} kept` : "")
            : t === "object"
              ? plural(cut ? cut.length : n, "key") + (cut ? ` · first ${cut.kept.toLocaleString("en-US")} kept` : "")
              : t === "string"
                ? `"${v as string}"` + (cut ? ` … (${cutText(cut)} kept)` : "")
                : String(v ?? "null")}
        </span>
      </div>,
    );
    if (container && isOpen) children(v, rel, depth + 1);
  };
  const children = (v: unknown, rel: string, depth: number) => {
    const list = Array.isArray(v) ? v.map((x, i) => [i, x] as const) : Object.entries(v as object);
    const limit = Array.isArray(v) ? (more[rel] ?? 100) : list.length;
    for (const [k, x] of list.slice(0, limit)) row(k, x, keyPath(rel, k), depth);
    if (list.length > limit) {
      const cut = cutAt(rel);
      rows.push(
        <div key={rel + "…"} className="grid min-h-6 grid-cols-[minmax(150px,210px)_64px_1fr] items-center pr-2.5 pl-1 text-2xs">
          <span className="font-mono text-muted-foreground" style={{ paddingLeft: depth * 14 + 16 }}>
            …
          </span>
          <span />
          <span className="text-muted-foreground italic">
            {cut ? `${(cut.kept - limit).toLocaleString("en-US")} more kept · ${(cut.length - cut.kept).toLocaleString("en-US")} not kept` : `${list.length - limit} more entries`}
            <button type="button" onClick={() => setMore((m) => ({ ...m, [rel]: limit + 100 }))} className="ml-1.5 cursor-pointer border-0 bg-transparent p-0 text-2xs text-primary not-italic underline underline-offset-2">
              Show more
            </button>
          </span>
        </div>,
      );
    }
  };
  if (props.value !== null && typeof props.value === "object") children(props.value, "", 0);
  else row("output", props.value, "", 0);
  return (
    <div role="tree" aria-label={props.label ?? "Output"}>
      {rows}
    </div>
  );
}

interface TableData {
  rel: string;
  list: Record<string, unknown>[];
  columns: [string, string][];
}

const isObjects = (v: unknown): v is Record<string, unknown>[] => Array.isArray(v) && v.length > 0 && v.every((x) => typeOf(x) === "object");

/** The output if it is a list of objects, else its first part that is one (e.g. items). */
function findTable(v: unknown): TableData | null {
  let found: [string, Record<string, unknown>[]] | undefined;
  if (isObjects(v)) found = ["", v];
  else if (typeOf(v) === "object") found = Object.entries(v as object).find((e): e is [string, Record<string, unknown>[]] => isObjects(e[1]));
  if (!found) return null;
  const [key, list] = found;
  const columns = new Map<string, string>();
  for (const o of list) for (const [k, x] of Object.entries(o)) if (!columns.get(k) || columns.get(k) === "null") columns.set(k, typeOf(x));
  return { rel: keyPath("", key), list, columns: [...columns] };
}

function Table(props: { table: TableData; selected: string | null; base: string; onSelect: (rel: string) => void }) {
  const { rel, list, columns } = props.table;
  const th = "sticky top-0 z-[1] h-7.5 border-r border-b border-border bg-muted px-2.5 text-left text-2xs font-medium whitespace-nowrap";
  const td = "h-6 max-w-45 cursor-pointer truncate border-r border-b border-border px-2.5 font-mono text-2xs whitespace-nowrap";
  return (
    <table aria-label="Output as table" className="min-w-full border-collapse">
      <thead>
        <tr>
          <th className={th + " w-9 text-right text-muted-foreground"}>#</th>
          {columns.map(([c, t]) => (
            <th key={c} className={th}>
              {c}
              <span className="block font-mono text-[10px] leading-none font-normal text-muted-foreground">{t}</span>
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {list.slice(0, 1000).map((o, i) => (
          <tr key={i} className="hover:bg-muted">
            <td className={td + " text-right text-muted-foreground tabular-nums"}>{i}</td>
            {columns.map(([c]) => {
              const v = o[c];
              const t = typeOf(v);
              const cell = keyPath(`${rel}[${i}]`, c);
              const on = props.selected === joinPath(props.base, cell);
              return (
                <td
                  key={c}
                  title={t === "object" || t === "list" ? JSON.stringify(v) : String(v ?? "null")}
                  aria-selected={on}
                  onClick={() => props.onSelect(cell)}
                  className={
                    td +
                    (t === "object" || t === "list" || t === "null" ? " font-sans text-muted-foreground italic" : t === "integer" || t === "number" ? " text-right tabular-nums" : "") +
                    (on ? " bg-accent text-accent-foreground outline-2 -outline-offset-2 outline-ring" : "")
                  }
                >
                  {t === "object" ? "{ … }" : t === "list" ? "[ … ]" : String(v ?? "null")}
                </td>
              );
            })}
          </tr>
        ))}
      </tbody>
    </table>
  );
}

/** The output as JSON: keys stand out, numbers and true/false/null in the colour of expressions. */
function JSONView(props: { value: unknown }) {
  const text = JSON.stringify(props.value, null, 2);
  const parts = text.split(/("(?:[^"\\]|\\.)*"(?=:)|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?|\btrue\b|\bfalse\b|\bnull\b)/g);
  return (
    <pre data-testid="data-json" className="m-0 px-3 py-2 font-mono text-2xs leading-relaxed text-foreground">
      {parts.map((p, i) => (i % 2 === 0 ? p : p.startsWith('"') ? <span key={i} className="font-medium">{p}</span> : <span key={i} className="text-expression">{p}</span>))}
    </pre>
  );
}

function ErrorPane(props: { id: string; data: StepData; entry?: number; notRun: number[] }) {
  const err = keyPath("results", props.id);
  return (
    <>
      <PaneHead title="Error" sub={props.entry ? `entry ${props.entry}` : "of the step"}>
        <button type="button" title="Copy the error" onClick={() => copy(props.data.error ?? "")} className={smallButton}>
          <CopyIcon width={12} height={12} />
          Copy
        </button>
      </PaneHead>
      <div data-testid="data-error" className="min-h-0 flex-1 overflow-auto border-t border-border">
        <Note tone="err">
          <b className="font-semibold break-words text-destructive">{props.data.error}</b>
          <div className="mt-1.5 text-muted-foreground">
            No output: the step failed.
            {props.notRun.length > 0 && ` ${props.notRun.length === 1 ? "Entry" : "Entries"} ${ranges(props.notRun)} did not run (continueOnEntryError is off).`}
          </div>
        </Note>
        <Note tone="info">
          In expressions the error is <span className="font-mono text-expression">{err}.error</span>
          {props.entry ? (
            <>
              ; each entry in <span className="font-mono text-expression">{`${err}.output.items[${props.entry - 1}].error`}</span>
            </>
          ) : null}
          .
        </Note>
      </div>
    </>
  );
}

/** "8–12", "3, 5–6". */
function ranges(ns: number[]): string {
  const out: string[] = [];
  for (let i = 0; i < ns.length; i++) {
    let j = i;
    while (j + 1 < ns.length && ns[j + 1] === ns[j] + 1) j++;
    out.push(j > i ? `${ns[i]}–${ns[j]}` : String(ns[i]));
    i = j;
  }
  return out.join(", ");
}

function StepLog(props: { lines: RunView["log"]; open: boolean; entry?: number; onShowInLog: () => void }) {
  const [open, setOpen] = useState(props.open);
  return (
    <div data-testid="data-log" className="shrink-0 border-t border-border">
      <div className="flex h-7 items-center gap-1.5 px-3 text-2xs text-muted-foreground">
        <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className="inline-flex cursor-pointer items-center gap-1.5 border-0 bg-transparent p-0 text-2xs text-muted-foreground">
          <ChevronIcon open={open} width={11} height={11} />
          <b className="font-medium text-foreground">Log of this step</b>
          {props.entry ? ` · entry ${props.entry}` : ""} · {plural(props.lines.length, "line")}
        </button>
        <button type="button" onClick={props.onShowInLog} className="ml-auto cursor-pointer border-0 bg-transparent p-0 text-2xs text-primary underline underline-offset-2">
          Show in Log
        </button>
      </div>
      {open && (
        <div className="max-h-33 overflow-auto">
          {props.lines.map((l, i) => (
            <div key={i} className={"grid min-h-5.5 grid-cols-[88px_44px_1fr] items-center gap-2 px-3 font-mono text-2xs whitespace-nowrap " + (l.level === "error" ? "bg-danger-soft" : "")}>
              <span className="text-muted-foreground">{l.time.slice(11, 23)}</span>
              <span className={"font-semibold " + (l.level === "error" ? "text-destructive" : l.level === "warn" ? "text-warning" : l.level === "debug" ? "text-muted-foreground" : "")}>{l.level}</span>
              <span title={l.message} className="truncate">
                {l.message}
              </span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
