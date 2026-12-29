import { useEffect, useMemo, useRef, useState } from "react";
import { formatDuration } from "../run";
import type { RunStatus } from "../runtypes";
import type { TriggerInfo } from "../forms";
import { dayLabel, errorTrigger, fetchRun, fetchRuns, olderRuns, runLabel, runsPage, timeOf, triggerLabel, type RunDetail, type RunFilter, type RunInfo } from "../runs";
import {
  AlertIcon,
  ChevronIcon,
  ClockIcon,
  CopyIcon,
  GlobeIcon,
  HistoryIcon,
  KindIcon,
  PencilIcon,
  ReloadIcon,
  TerminalIcon,
  TriggerTypeIcon,
  WorkflowIcon,
} from "./Icons";
import { CloseButton } from "./CloseButton";

/**
 * The list of runs of the project (mockup S26d, states "list", "filter" and "empty"): runs of
 * the editor, of triggers and of runnel run from the run history, newest first and grouped by
 * day, with filters for status, file and trigger. Running runs and new ones appear without
 * reloading (tick changes on run.started and run.finished events). The panel on the right shows the
 * selected run.
 */
export function RunsView(props: {
  active: boolean;
  /** Changes when a run starts or ends. */
  tick: number;
  /** Workflows and pipelines of the project for the file filter. */
  files: string[];
  triggers: TriggerInfo[];
  keepDays?: number;
  maxRuns?: number;
  onOpenFile: (path: string) => void;
  /** Opens the run on the canvas of its file (S26e2). */
  onOpenRun: (path: string, id: string) => void;
  onSummary: (text: string | null) => void;
  /**
   * Sets the filter, e.g. "All runs of this file" from the canvas, and selects a run, e.g. the run
   * whose end started an after trigger (S74d); seq changes with every request.
   */
  request?: { filter: RunFilter; select?: string; seq: number } | null;
}) {
  const [filter, setFilter] = useState<RunFilter>({});
  const [selected, setSelected] = useState<string | null>(null);
  const { request } = props;
  useEffect(() => {
    if (!request) return;
    setFilter(request.filter);
    if (request.select) setSelected(request.select);
  }, [request]);
  const [runs, setRuns] = useState<RunInfo[] | null>(null);
  const runsRef = useRef(runs);
  runsRef.current = runs;
  const [more, setMore] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [detail, setDetail] = useState<RunDetail | null>(null);
  const { onSummary, active, tick } = props;

  // Counts the first pages: an older page asked for before belongs to another list.
  const listGen = useRef(0);
  // The first page, again when the filter changes or a run starts or ends; then the older runs loaded before stay.
  const listFilter = useRef<RunFilter | null>(null);
  useEffect(() => {
    listGen.current++;
    const again = listFilter.current === filter;
    listFilter.current = filter;
    let live = true;
    fetchRuns(filter).then(
      (list) => {
        if (!live) return;
        const older = again && list.length === runsPage ? olderRuns(runsRef.current ?? [], list) : [];
        setRuns([...list, ...older]);
        if (older.length === 0) setMore(list.length === runsPage);
        setError(null);
      },
      (err: unknown) => live && setError(err instanceof Error ? err.message : String(err)),
    );
    return () => {
      live = false;
    };
  }, [filter, tick]);

  const selectedRun = runs?.find((r) => r.id === selected);
  const selectedStatus = selectedRun?.status;
  useEffect(() => {
    if (!selected) return setDetail(null);
    let live = true;
    fetchRun(selected).then(
      (d) => live && setDetail(d),
      () => live && setDetail(null),
    );
    return () => {
      live = false;
    };
  }, [selected, selectedStatus]);

  useEffect(() => {
    if (!active || !runs) return;
    const running = runs.filter((r) => r.status === "running").length;
    const n = `${runs.length}${more ? "+" : ""} ${runs.length === 1 ? "run" : "runs"}`;
    onSummary(filter.path ? `${n} of ${filter.path.slice(filter.path.lastIndexOf("/") + 1)}` : running > 0 ? `${n} · ${running} running` : n);
  }, [active, runs, more, filter.path, onSummary]);

  const loadOlder = () => {
    const last = runs?.[runs.length - 1];
    if (!last) return;
    const gen = listGen.current;
    fetchRuns(filter, last.id).then(
      (list) => {
        if (gen !== listGen.current) return;
        setRuns((r) => [...(r ?? []), ...list.filter((x) => !r?.some((y) => y.id === x.id))]);
        setMore(list.length === runsPage);
      },
      (err: unknown) => gen === listGen.current && setError(err instanceof Error ? err.message : String(err)),
    );
  };

  const filtered = !!(filter.status || filter.path || filter.trigger);
  const triggerOptions = useMemo(
    () => [
      ["editor", "Editor"],
      ["cli", "runnel run"],
      [errorTrigger, "Error workflow"],
      ...props.triggers.map((t) => [`${t.type}:${t.name}`, `${t.type}:${t.name}`]),
    ],
    [props.triggers],
  );

  return (
    <div className="grid min-h-0 flex-1 grid-cols-[1fr_320px]" data-testid="runs-view">
      <div className="flex min-h-0 min-w-0 flex-col">
        <div className="flex h-11 shrink-0 items-center gap-2 border-b border-border px-4" role="toolbar" aria-label="Filter">
          <span className="label-caps mr-0.5">Filter</span>
          <FilterSelect
            label="Status"
            value={filter.status ?? ""}
            options={[["running", "Running"], ["succeeded", "Succeeded"], ["failed", "Failed"], ["cancelled", "Cancelled"]]}
            onChange={(v) => setFilter((f) => ({ ...f, status: (v || undefined) as RunStatus | undefined }))}
          />
          <FilterSelect
            label="File"
            value={filter.path ?? ""}
            all="All files"
            options={[...new Set([...props.files, ...(filter.path ? [filter.path] : [])])].map((p) => [p, p])}
            onChange={(v) => setFilter((f) => ({ ...f, path: v || undefined }))}
          />
          <FilterSelect
            label="Trigger"
            value={filter.trigger ?? ""}
            options={triggerOptions}
            onChange={(v) => setFilter((f) => ({ ...f, trigger: v || undefined }))}
          />
          {filtered && (
            <button type="button" onClick={() => setFilter({})} className="cursor-pointer border-0 bg-transparent px-1 text-xs font-medium text-primary">
              Clear filters
            </button>
          )}
          <span className="flex-1" />
          <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground" title="Running and new runs appear without reloading">
            <span className="size-1.75 rounded-full bg-success" />
            Live
          </span>
          <button
            type="button"
            title="Reload"
            aria-label="Reload"
            onClick={() => setFilter((f) => ({ ...f }))}
            className="grid size-7 cursor-pointer place-items-center rounded-md border border-input bg-background text-foreground"
          >
            <ReloadIcon width={14} height={14} />
          </button>
        </div>
        {error && (
          <div role="alert" className="flex gap-2 border-b border-border bg-danger-soft px-4 py-2 text-xs text-destructive">
            <span>✖</span>
            <span className="min-w-0 break-words">Could not load the runs: {error}</span>
          </div>
        )}
        {runs && runs.length === 0 ? (
          <Empty filtered={filtered} keep={<Keep {...props} />} onClear={() => setFilter({})} />
        ) : (
          <div className="min-h-0 flex-1 overflow-auto text-xs" role="table" aria-label="Runs">
            <div role="row" className={rowClass + " sticky top-0 z-[1] h-7 bg-muted text-2xs font-semibold text-muted-foreground"}>
              <span role="columnheader">Status</span>
              <span role="columnheader">Started ↓</span>
              <span role="columnheader" className="text-right">
                Duration
              </span>
              <span role="columnheader">File</span>
              <span role="columnheader">Trigger</span>
              <span role="columnheader">Env.</span>
            </div>
            {(runs ?? []).map((r, i) => (
              <RunRow key={r.id} run={r} day={i === 0 || dayLabel(runs![i - 1].startedAt) !== dayLabel(r.startedAt)} selected={r.id === selected} onSelect={() => setSelected(r.id)} />
            ))}
            {runs && (
              <div className="flex h-10 items-center gap-3 px-4 text-muted-foreground">
                <span>{more ? `Newest ${runs.length} runs` : runs.length === 1 ? "1 run" : `${runs.length} runs`}</span>
                {more && (
                  <button type="button" onClick={loadOlder} className="h-6.5 cursor-pointer rounded-md border border-input bg-background px-2.5 text-xs font-medium text-foreground">
                    Load older runs
                  </button>
                )}
                <span className="flex-1" />
                <Keep {...props} />
              </div>
            )}
          </div>
        )}
      </div>
      <section aria-label="Run" className="flex min-h-0 flex-col border-l border-border bg-background">
        <div className="flex h-9 shrink-0 items-center border-b border-border px-4">
          <span className="label-caps">Run</span>
          <span className="flex-1" />
          {selected && (
            <CloseButton size="panel" label="Close the run" title="Close" onClick={() => setSelected(null)} />
          )}
        </div>
        <div className="min-h-0 flex-1 overflow-auto">
          {detail && selected === detail.id ? (
            <Details
              key={detail.id}
              run={detail}
              triggers={props.triggers}
              onOpenFile={props.onOpenFile}
              onOpenRun={() => props.onOpenRun(detail.path, detail.id)}
              onSelectRun={setSelected}
              tick={tick}
            />
          ) : (
            <p className="m-4 text-xs text-muted-foreground">Select a run to see its details.</p>
          )}
        </div>
      </section>
    </div>
  );
}

// The trigger column holds after:<name> (mockup S74d).
const rowClass = "grid grid-cols-[104px_64px_52px_minmax(120px,1fr)_minmax(96px,210px)_40px] items-center gap-2.5 px-4 whitespace-nowrap";

const statusInfo: Record<RunStatus, { symbol: string; text: string; color: string; dot: string }> = {
  running: { symbol: "", text: "Running", color: "text-status-running", dot: "bg-status-running text-background" },
  succeeded: { symbol: "✔", text: "Succeeded", color: "text-status-success", dot: "bg-status-success text-background" },
  failed: { symbol: "✖", text: "Failed", color: "text-status-failed", dot: "bg-status-failed text-background" },
  cancelled: { symbol: "■", text: "Cancelled", color: "text-muted-foreground", dot: "bg-status-skipped text-tiefe-0" },
};

/** The status with symbol and word (functional colours never without a symbol). */
export function RunStatusLabel({ status }: { status: RunStatus }) {
  const s = statusInfo[status];
  return (
    <span className={"inline-flex items-center gap-1.5 font-semibold " + s.color}>
      <span className={"grid size-4 shrink-0 place-items-center rounded-full text-[9px] " + s.dot}>
        {status === "running" ? <span className="size-2 animate-spin rounded-full border-2 border-current border-r-transparent motion-reduce:animate-none" /> : s.symbol}
      </span>
      {s.text}
    </span>
  );
}

/** The trigger as a chip: schedule, http call, the end of another run (after), a mail, runnel run or the editor. */
export function TriggerChip({ trigger }: { trigger?: string }) {
  const own = ["after", "mail"].find((t) => trigger?.startsWith(t + ":"));
  if (own) return <Chip trigger={trigger} icon={<TriggerTypeIcon type={own} width={11} height={11} className="shrink-0" />} />;
  const Icon = !trigger ? PencilIcon : trigger === "cli" ? TerminalIcon : trigger === errorTrigger ? AlertIcon : trigger.startsWith("http:") ? GlobeIcon : ClockIcon;
  return <Chip trigger={trigger} icon={<Icon width={11} height={11} className="shrink-0" />} />;
}

function Chip({ trigger, icon }: { trigger?: string; icon: React.ReactNode }) {
  return (
    <span className={"inline-flex h-5 max-w-full items-center gap-1 truncate rounded-full bg-secondary px-2 text-[10px] font-medium text-secondary-foreground " + (trigger && trigger !== errorTrigger ? "font-mono" : "")}>
      {icon}
      <span className="truncate">{triggerLabel(trigger)}</span>
    </span>
  );
}

function RunRow(props: { run: RunInfo; day: boolean; selected: boolean; onSelect: () => void }) {
  const r = props.run;
  const name = r.path.slice(r.path.lastIndexOf("/") + 1);
  return (
    <>
      {props.day && (
        <div role="row" className="flex h-6 items-center border-b border-border px-4 text-2xs font-semibold text-muted-foreground">
          <span role="cell">{dayLabel(r.startedAt)}</span>
        </div>
      )}
      <div
        role="row"
        aria-selected={props.selected}
        tabIndex={0}
        onClick={props.onSelect}
        onKeyDown={(e) => {
          if (e.key !== "Enter" && e.key !== " ") return;
          e.preventDefault(); // Space would scroll the list
          props.onSelect();
        }}
        className={rowClass + " h-8.5 cursor-default border-b border-border " + (props.selected ? "bg-accent text-accent-foreground" : "hover:bg-muted")}
      >
        <span role="cell">
          <RunStatusLabel status={r.status} />
        </span>
        <span role="cell" className="font-mono text-2xs">
          {timeOf(r.startedAt)}
        </span>
        <span role="cell" className="text-right font-mono text-2xs">
          {r.status === "running" ? "…" : formatDuration(r.durationMs)}
        </span>
        <span role="cell" className="inline-flex min-w-0 items-center gap-1.5" title={r.path}>
          <KindIcon kind={r.kind} width={14} height={14} className="shrink-0 text-muted-foreground" />
          <span className="truncate">{name}</span>
        </span>
        <span role="cell" className="min-w-0">
          <TriggerChip trigger={r.trigger} />
        </span>
        <span role="cell" className="truncate font-mono text-2xs">
          {r.environment}
        </span>
      </div>
    </>
  );
}

/** How long runs are kept (settings.history in project.yaml, S26c). */
function Keep(props: { keepDays?: number; maxRuns?: number; onOpenFile: (path: string) => void }) {
  return (
    <span className="text-xs text-muted-foreground">
      Kept for {props.keepDays ?? 30} days, at most {(props.maxRuns ?? 10000).toLocaleString("en-US")} runs ·{" "}
      <button type="button" onClick={() => props.onOpenFile("project.yaml")} className="cursor-pointer border-0 bg-transparent p-0 text-xs text-primary underline">
        project.yaml
      </button>
    </span>
  );
}

function Empty(props: { filtered: boolean; keep: React.ReactNode; onClear: () => void }) {
  return (
    <div className="grid flex-1 place-items-center p-8">
      <div className="max-w-105 text-center text-muted-foreground">
        <span className="inline-grid size-11 place-items-center rounded-full bg-muted">
          <HistoryIcon width={22} height={22} />
        </span>
        {props.filtered ? (
          <>
            <h2 className="mt-3 mb-1 text-md font-semibold text-foreground">No runs match the filters</h2>
            <button type="button" onClick={props.onClear} className="cursor-pointer border-0 bg-transparent text-sm font-medium text-primary">
              Clear filters
            </button>
          </>
        ) : (
          <>
            <h2 className="mt-3 mb-1 text-md font-semibold text-foreground">No runs yet</h2>
            <p className="m-0 mb-2">
              Runs from the editor, from triggers and from <span className="font-mono">runnel run</span> appear here as soon as they start.
            </p>
            {props.keep}
          </>
        )}
      </div>
    </div>
  );
}

/** A select of the filter bar; a set filter is highlighted and has × to clear it. */
function FilterSelect(props: { label: string; value: string; all?: string; options: string[][]; onChange: (v: string) => void }) {
  const set = props.value !== "";
  return (
    <span
      className={
        "relative inline-flex h-7 items-center gap-1.5 rounded-md border pr-2 pl-2.5 text-xs whitespace-nowrap " +
        (set ? "border-ring bg-accent text-accent-foreground" : "border-input bg-background")
      }
    >
      <span className={set ? "opacity-80" : "text-muted-foreground"}>{props.label}</span>
      <select
        aria-label={props.label}
        value={props.value}
        onChange={(e) => props.onChange(e.target.value)}
        className="max-w-55 cursor-pointer appearance-none border-0 bg-transparent p-0 pr-4 text-xs text-inherit outline-none"
      >
        <option value="">{props.all ?? "All"}</option>
        {props.options.map(([v, label]) => (
          <option key={v} value={v}>
            {label}
          </option>
        ))}
      </select>
      {set ? (
        <CloseButton size="chip" label={`Clear ${props.label.toLowerCase()}`} title="Clear" onClick={() => props.onChange("")} className="-ml-4" />
      ) : (
        <ChevronIcon open width={14} height={14} className="pointer-events-none -ml-4 text-muted-foreground" />
      )}
    </span>
  );
}

/** The selected run (GET /runs/{id}): error, where it came from, its parameters, the status of each action and its log. */
function Details(props: { run: RunDetail; triggers: TriggerInfo[]; onOpenFile: (path: string) => void; onOpenRun: () => void; onSelectRun: (id: string) => void; tick: number }) {
  const r = props.run;
  const [log, setLog] = useState(false);
  const [actions, setActions] = useState(true);
  const related = useRelatedRuns(r, props.tick);
  const failed = r.actions.filter((a) => a.status === "failed").length;
  const trigger = r.trigger && props.triggers.find((t) => `${t.type}:${t.name}` === r.trigger);
  const params = Object.entries(r.params ?? {});
  const fileLink = (path: string) => (
    <button type="button" onClick={() => props.onOpenFile(path)} className="cursor-pointer border-0 bg-transparent p-0 text-left font-mono text-2xs break-all text-primary underline">
      {path}
    </button>
  );
  return (
    <div data-testid="run-details">
      <div className="px-4 pt-3.5 pb-2">
        <div className="text-sm">
          <RunStatusLabel status={r.status} />
        </div>
        <h3 className="mt-1.5 mb-0.5 font-mono text-sm font-semibold break-all">{r.path.slice(r.path.lastIndexOf("/") + 1)}</h3>
        <div className="text-2xs text-muted-foreground">
          {dayLabel(r.startedAt).split(" · ")[0]} {timeOf(r.startedAt)}
          {r.finishedAt && ` – ${timeOf(r.finishedAt)}`}
          {r.status !== "running" && ` · ${formatDuration(r.durationMs)}`}
        </div>
        {related.length > 0 && (
          <div className="mt-1 flex flex-col gap-0.5 text-2xs text-muted-foreground" data-testid="run-relation">
            {related.map((x) => (
              <span key={x.kind + x.id}>
                {relationText[x.kind]}{" "}
                {x.run ? (
                  <button
                    type="button"
                    title={x.run.id}
                    onClick={() => props.onSelectRun(x.run!.id)}
                    className="cursor-pointer border-0 bg-transparent p-0 text-left font-mono text-2xs break-all text-primary underline"
                  >
                    {runLabel(x.run)}
                  </button>
                ) : (
                  <span className="font-mono" title="The run is no longer in the run history">
                    {x.id}
                  </span>
                )}
                {x.via && <span className="font-mono"> ({x.via})</span>}
              </span>
            ))}
          </div>
        )}
      </div>
      <div className="flex gap-2 px-4 pb-3">
        <button
          type="button"
          onClick={props.onOpenRun}
          className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border border-primary bg-primary px-2.5 text-xs font-medium text-primary-foreground"
        >
          <WorkflowIcon width={14} height={14} />
          Open on canvas
        </button>
        <button
          type="button"
          title="Copy run ID"
          onClick={() => void navigator.clipboard?.writeText(r.id)}
          className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border border-input bg-background px-2.5 text-xs font-medium"
        >
          <CopyIcon width={14} height={14} />
          Copy ID
        </button>
      </div>
      {r.error && (
        <div role="alert" className="mx-4 mb-3 rounded-md bg-danger-soft px-2.5 py-2 text-xs break-words text-destructive">
          ✖ {r.error}
        </div>
      )}
      <dl className="m-0 grid grid-cols-[92px_1fr] gap-x-2.5 gap-y-1.5 px-4 pb-3 text-xs">
        <dt className="text-muted-foreground">Run ID</dt>
        <dd className="m-0 font-mono text-2xs">{r.id}</dd>
        <dt className="text-muted-foreground">File</dt>
        <dd className="m-0">{fileLink(r.path)}</dd>
        <dt className="text-muted-foreground">Trigger</dt>
        <dd className="m-0">{trigger ? <>{fileLink(trigger.file)} <span className="text-muted-foreground">({trigger.type})</span></> : <span className={r.trigger ? "font-mono text-2xs" : ""}>{triggerLabel(r.trigger)}</span>}</dd>
        {r.client && (
          <>
            <dt className="text-muted-foreground">Caller</dt>
            <dd className="m-0 font-mono text-2xs">{r.client}</dd>
          </>
        )}
        <dt className="text-muted-foreground">Environment</dt>
        <dd className="m-0 font-mono text-2xs">{r.environment || "–"}</dd>
        {params.length > 0 && (
          <>
            <dt className="text-muted-foreground">Parameters</dt>
            <dd className="m-0 font-mono text-2xs break-all">
              {params.map(([k, v]) => (
                <div key={k}>
                  {k} = {v}
                </div>
              ))}
            </dd>
          </>
        )}
      </dl>
      <section className="border-t border-border" aria-label="Actions">
        <h4 className="m-0 flex h-8.5 items-center gap-1.5 px-4 text-xs font-semibold">
          <button type="button" aria-expanded={actions} onClick={() => setActions((a) => !a)} className="-ml-1 inline-flex cursor-pointer items-center gap-1.5 border-0 bg-transparent p-0 text-xs font-semibold">
            <ChevronIcon open={actions} width={12} height={12} className="text-muted-foreground" />
            {r.kind === "pipeline" ? "Transforms" : "Actions"}
          </button>
          <span className="ml-auto font-mono text-2xs font-normal text-muted-foreground">
            {r.actions.length}
            {failed > 0 && ` · ${failed} failed`}
          </span>
        </h4>
        {actions && r.actions.length > 0 && (
          <div className="mx-4 mb-3 rounded-md border border-border text-xs">
            {r.actions.map((a) => (
              <div key={a.id} title={a.error} className="grid h-7 grid-cols-[18px_1fr_auto] items-center gap-2 border-b border-border px-2.5 last:border-b-0">
                <span className={"text-center text-2xs font-bold " + actionColor[a.status]}>{actionSymbol[a.status]}</span>
                <span className="truncate">
                  {a.id} <span className="font-mono text-2xs text-muted-foreground">{a.type}</span>
                </span>
                <span className="font-mono text-2xs text-muted-foreground">{ended.has(a.status) ? formatDuration(a.durationMs ?? 0) : "–"}</span>
              </div>
            ))}
          </div>
        )}
      </section>
      <section className="border-t border-border" aria-label="Log">
        <h4 className="m-0 flex h-8.5 items-center gap-1.5 px-4 text-xs font-semibold">
          <button type="button" aria-expanded={log} onClick={() => setLog((l) => !l)} className="-ml-1 inline-flex cursor-pointer items-center gap-1.5 border-0 bg-transparent p-0 text-xs font-semibold">
            <ChevronIcon open={log} width={12} height={12} className="text-muted-foreground" />
            Log
          </button>
          <span className="ml-auto font-mono text-2xs font-normal text-muted-foreground">
            {r.log.length} {r.log.length === 1 ? "line" : "lines"}
          </span>
        </h4>
        {log && (
          <div className="mx-4 mb-3 font-mono text-2xs" role="log" aria-label="Run log">
            {r.logTruncated && <div className="mb-1 text-muted-foreground">The oldest lines are not kept.</div>}
            {r.log.map((l, i) => (
              <div key={i} className={"py-0.5 break-words " + (l.level === "error" ? "text-destructive" : l.level === "warn" ? "text-warning" : l.level === "debug" ? "text-muted-foreground" : "")}>
                <span className="text-muted-foreground">{timeOf(l.time)}</span> {l.actionId && <b>{l.actionId}: </b>}
                {l.message}
              </div>
            ))}
          </div>
        )}
      </section>
    </div>
  );
}

type RelationKind = "for" | "after" | "reported" | "started";

const relationText: Record<RelationKind, string> = { for: "for run", after: "after run", reported: "reported by", started: "started" };

/** A run linked to a run; run is missing when it is no longer kept, via names the after trigger. */
interface Relation {
  kind: RelationKind;
  id: string;
  run?: RunInfo;
  via?: string;
}

/** How many runs an ended run started, at most, that the details list. */
const startedRuns = 20;

/**
 * The runs linked to a run, again when runs start (tick), since those it started start after it
 * has ended: its parent, for a run of the error workflow the failed run it reports ("for run …",
 * ADR 0027, S72b), for a run of an after trigger the run whose end started it ("after run …",
 * S74d); then the runs it started: the run of the error workflow that reports it ("reported by …")
 * and those of after triggers ("started … (trigger)").
 */
function useRelatedRuns(r: RunDetail, tick: number): Relation[] {
  const [related, setRelated] = useState<Relation[]>([]);
  const { id, parent, status, trigger } = r;
  const parentKind: RelationKind | null = !parent ? null : trigger === errorTrigger ? "for" : trigger?.startsWith("after:") ? "after" : null;
  useEffect(() => {
    let live = true;
    const up: Promise<Relation[]> = parentKind
      ? fetchRun(parent!).then(
          (p) => [{ kind: parentKind, id: parent!, run: p }],
          () => [{ kind: parentKind, id: parent! }],
        )
      : Promise.resolve([]);
    const down: Promise<Relation[]> =
      status === "running"
        ? Promise.resolve([])
        : fetchRuns({ parent: id }, undefined, startedRuns).then(
            (list) =>
              list.flatMap((c): Relation[] =>
                c.trigger === errorTrigger ? [{ kind: "reported", id: c.id, run: c }] : c.trigger?.startsWith("after:") ? [{ kind: "started", id: c.id, run: c, via: c.trigger.slice(6) }] : [],
              ),
            () => [],
          );
    // The error workflow first, then the after triggers.
    void Promise.all([up, down]).then(([a, b]) => live && setRelated([...a, ...b.filter((x) => x.kind === "reported"), ...b.filter((x) => x.kind === "started")]));
    return () => {
      live = false;
    };
  }, [id, parent, status, parentKind, tick]);
  return related;
}

/** Statuses of an action that ran; the server leaves out a duration of 0. */
const ended = new Set(["succeeded", "failed", "cancelled"]);

const actionSymbol: Record<string, string> = { succeeded: "✔", failed: "✖", cancelled: "■", skipped: "–", running: "●", waiting: "⧗", pending: "·" };
const actionColor: Record<string, string> = {
  succeeded: "text-status-success",
  failed: "text-status-failed",
  running: "text-status-running",
  waiting: "text-status-waiting",
};
