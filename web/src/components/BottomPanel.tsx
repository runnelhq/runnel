import { useEffect, useEffectEvent, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { usePanelsContext } from "../panels";
import { useProjectSearch } from "../search";
import { SearchPanel, searchBadge } from "./SearchPanel";
import { formatDuration, type RunView } from "../run";
import { problemTarget, type Problem, type Workflow } from "../workflow";
import { BracesIcon, ChevronIcon, FlaskIcon, SearchIcon } from "./Icons";
import { pluginInMessage } from "../plugins";
import { askSetSecret, openFile } from "../reference";
import { ResizeHandle, useObservedSize, useStoredSize } from "./Splitter";
import { keyHint } from "../shortcuts";

/** Names of fields for "Where", as labelled in the properties panel. */
const fieldLabels: Record<string, string> = {
  id: "ID",
  description: "Description",
  timeout: "Timeout",
  retry: "Retry",
  "retry.strategy": "Backoff strategy",
  continueOnError: "Continue on error",
  join: "Join",
  joinTimeout: "Join timeout",
  when: "Condition",
  loop: "Loop link",
  disabled: "Disabled",
  name: "Name",
  "settings.timeout": "Timeout",
  "settings.maxConcurrentRuns": "Max. concurrent runs",
  "settings.maxErrors": "Max errors",
  parameters: "Parameters",
  outputs: "Outputs",
};

export function fieldLabel(key: string): string {
  if (fieldLabels[key]) return fieldLabels[key];
  const name = key.replace(/^with\./, "");
  return name.charAt(0).toUpperCase() + name.slice(1).replace(/([a-z])([A-Z])/g, "$1 $2").toLowerCase();
}

/** Where a problem is, e.g. "notify · Message", "Link #3 · Condition" or "Workflow · Name". */
function where(wf: Workflow, p: Problem): string {
  const t = problemTarget(wf, p);
  if (!t) return "—";
  // A field of a parameter or output: its name and the field, e.g. "COUNT · Default".
  const entry = t.field?.match(/^(parameters|outputs)\[(\d+)\]\.(\w+)$/);
  if (entry) {
    const list = entry[1] === "parameters" ? wf.parameters : wf.outputs;
    return `${list?.[Number(entry[2])]?.name || `#${Number(entry[2]) + 1}`} · ${fieldLabel(entry[3])}`;
  }
  const field = t.field ? ` · ${fieldLabel(t.field)}` : "";
  if (t.action) return t.action + field;
  if (t.link !== undefined) return `Link #${t.link + 1}${field}`;
  return `${wf.kind === "pipeline" ? "Pipeline" : "Workflow"}${field}`;
}

export type BottomTab = "problems" | "log" | "preview" | "data" | "search" | "tests";

/** Height of the panel below its tabs: the default per tab (as before E27) and the smallest; at most 70 % of the room below the file bar. */
const bottomHeights: Record<BottomTab, number> = { problems: 168, log: 198, preview: 230, data: 412, search: 300, tests: 230 };
const minBottom = 120;

const debugKey = "runnel.log.debug";

/** Debug lines are shown by default; the choice is remembered in the browser (decision for mockup E8). */
function useDebug(): [boolean, (on: boolean) => void] {
  const [on, setOn] = useState(() => {
    try {
      return localStorage.getItem(debugKey) !== "off";
    } catch {
      return true;
    }
  });
  return [
    on,
    (v: boolean) => {
      setOn(v);
      try {
        localStorage.setItem(debugKey, v ? "on" : "off");
      } catch {
        // not remembered
      }
    },
  ];
}

/**
 * The panel below the canvas (mockups E7, E8) with the tabs "Problems" and "Log". Both are
 * collapsed to their tab until opened. Problems: a table of message, place and line; a click
 * selects the action or link and shows the field in the properties panel. Log: the lines of
 * the current or last run, following it while it runs.
 */
export function BottomPanel(props: {
  /** null while the file cannot be read as a graph (problems are still listed, E9). */
  workflow: Workflow | null;
  pipeline: boolean;
  /** Whether the tab "Log" is shown (only files that run, E10). */
  log?: boolean;
  /** The data preview of a pipeline (S44): its content, whether it failed, and how to end it. */
  preview?: { content: ReactNode; failed: boolean; onClose: () => void } | null;
  /** The data of the chosen step in the last run of a workflow (mockup E23): its content and whether that step failed. */
  /** inner: the data of a step inside a call of a composite action (mockup E44a, state inner). */
  data?: { content: ReactNode; failed: boolean; following: boolean; inner?: boolean } | null;
  /** The tests of the project (mockup E46a, state list): the list and how many failed in this session. */
  tests?: { content: ReactNode; failed: number } | null;
  problems: Problem[];
  tab: BottomTab | null;
  onTab: (tab: BottomTab | null) => void;
  onOpen: (p: Problem) => void;
  /** Opens the overview of a plugin named by a problem (S52b2). */
  onOpenPlugin?: (name: string) => void;
  run: RunView | null;
  /** A request to show the first line of an action (from the properties panel); seq changes with every request. */
  logFocus?: { actionId: string; seq: number } | null;
  onSelectAction: (id: string) => void;
}) {
  const { problems } = props;
  // The tab "Search" (mockup E28) is shared by all files: while it is open, it is the open tab.
  const search = useProjectSearch();
  // While the canvas is maximized (mockup E30), only the tabs show; choosing one ends maximizing.
  const panels = usePanelsContext();
  const maximized = !!panels?.maximized;
  const tab: BottomTab | null = maximized ? null : search?.open ? "search" : props.tab;
  const host = search?.host;
  useEffect(() => host?.(), [host]);
  // A tab opened by the file (e.g. Log when a run starts) takes the place of the search.
  const lastTab = useRef(props.tab);
  const closeSearch = search?.close;
  useEffect(() => {
    if (props.tab === lastTab.current) return;
    lastTab.current = props.tab;
    if (props.tab) closeSearch?.();
  }, [props.tab, closeSearch]);
  const body =
    tab === "problems" ? (
      <ProblemsTable {...props} />
    ) : tab === "preview" ? (
      props.preview?.content
    ) : tab === "data" ? (
      props.data?.content
    ) : tab === "tests" ? (
      props.tests?.content
    ) : tab === "search" ? (
      <SearchPanel />
    ) : tab === "log" && props.log !== false ? (
      <LogView run={props.run} pipeline={props.pipeline} focus={props.logFocus} onSelectAction={props.onSelectAction} />
    ) : null;
  const errors = problems.filter((p) => p.severity === "error").length;
  const failedMark = <span className="inline-grid h-4 min-w-4.5 place-items-center rounded-full bg-danger-soft px-1.25 text-[10px] font-semibold text-destructive">!</span>;
  const tabButton = (t: BottomTab, label: ReactNode, extra?: ReactNode) => (
    <PanelTab
      key={t}
      open={tab === t}
      onClick={() => {
        search?.close();
        if (maximized) panels?.bottomShown();
        props.onTab(tab === t ? null : t);
      }}
    >
      {label}
      {extra}
    </PanelTab>
  );
  return (
    <PanelShell tab={tab} body={body}>
      {tabButton(
        "problems",
        "Problems",
        problems.length > 0 && (
          <span
            data-testid="problem-count"
            className={
              "inline-grid h-4 min-w-4.5 place-items-center rounded-full px-1.25 text-[10px] font-semibold " +
              (errors > 0 ? "bg-danger-soft text-destructive" : "bg-warning-soft text-warning")
            }
          >
            {problems.length}
          </span>
        ),
      )}
      {props.log !== false && tabButton("log", "Log")}
      {props.data &&
        tabButton(
          "data",
          <>
            <BracesIcon width={13} height={13} />
            Data
          </>,
          props.data.failed && failedMark,
        )}
      {props.tests &&
        tabButton(
          "tests",
          <>
            <FlaskIcon width={13} height={13} />
            Tests
          </>,
          props.tests.failed > 0 && (
            <span data-testid="tests-failed" className="inline-grid h-4 min-w-4.5 place-items-center rounded-full bg-danger-soft px-1.25 text-[10px] font-semibold text-destructive">
              ✖ {props.tests.failed}
            </span>
          ),
        )}
      {search && (
        <SearchTab
          open={tab === "search"}
          onClick={() => {
            if (maximized) panels?.bottomShown();
            if (tab !== "search") return search.show();
            search.close();
            props.onTab(null);
          }}
        />
      )}
      {props.data?.following && tab === "data" && (
        <span className="ml-auto text-2xs text-muted-foreground">{props.data.inner ? "Inner step of the run · follows the selection" : "Follows the selection on the canvas"}</span>
      )}
      {tab === "search" && <CloseSearch />}
      {props.preview && tabButton("preview", "Preview", props.preview.failed && failedMark)}
      {props.preview && (
        <button
          type="button"
          title="End the preview"
          aria-label="End the preview"
          onClick={props.preview.onClose}
          className={(tab === "search" ? "" : "ml-auto ") + "cursor-pointer border-0 bg-transparent px-2 text-muted-foreground hover:text-foreground"}
        >
          ×
        </button>
      )}
    </PanelShell>
  );
}

/** A tab of the panel below, collapsed to its name until opened. */
function PanelTab(props: { open: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      aria-expanded={props.open}
      onClick={props.onClick}
      className={
        "inline-flex h-6.5 cursor-pointer items-center gap-1.5 rounded-sm border-0 px-2.5 text-xs " +
        (props.open ? "bg-muted font-medium text-foreground" : "bg-transparent text-muted-foreground hover:text-foreground")
      }
    >
      <ChevronIcon open={props.open} width={12} height={12} />
      {props.children}
    </button>
  );
}

/** The tab "Search" with the number of matches (mockup E28). */
function SearchTab(props: { open: boolean; onClick: () => void }) {
  const search = useProjectSearch();
  const badge = search ? searchBadge(search) : null;
  return (
    <PanelTab open={props.open} onClick={props.onClick}>
      <SearchIcon width={13} height={13} />
      Search
      {badge && (
        <span data-testid="search-count" className="inline-grid h-4 min-w-4.5 place-items-center rounded-full bg-secondary px-1.25 text-[10px] font-semibold text-secondary-foreground">
          {badge}
        </span>
      )}
    </PanelTab>
  );
}

function CloseSearch() {
  const search = useProjectSearch();
  return (
    <button
      type="button"
      title="Close the search"
      aria-label="Close the search"
      onClick={search?.close}
      className="ml-auto cursor-pointer border-0 bg-transparent px-2 text-muted-foreground hover:text-foreground"
    >
      ×
    </button>
  );
}

/**
 * The search alone in a panel below (mockup E28), for files and views without their own panel
 * (documents, data files, the list of runs, no open file).
 */
export function SearchBottomPanel() {
  const search = useProjectSearch();
  const panels = usePanelsContext();
  if (!search?.open || search.hosts > 0 || panels?.maximized) return null;
  return (
    <PanelShell tab="search" body={<SearchPanel />} label="Search">
      <SearchTab open onClick={search.close} />
      <CloseSearch />
    </PanelShell>
  );
}

/** The frame of the panel below: the bar of tabs, the handle to resize it and the body of the open tab. */
function PanelShell(props: { tab: BottomTab | null; body: ReactNode; label?: string; children: ReactNode }) {
  const { tab, body } = props;
  const section = useRef<HTMLElement>(null);
  const room = useObservedSize(section, true).height;
  const [stored, setStored] = useStoredSize(tab ? `runnel.layout.bottomHeight.${tab}` : null);
  const max = Math.max(minBottom, Math.round(room * 0.7));
  const height = tab ? Math.min(Math.max(stored ?? bottomHeights[tab], minBottom), room > 0 ? Math.round(room * 0.7) : Infinity) : 0;
  return (
    <section ref={section} aria-label={props.label ?? "Problems and log"} className="relative shrink-0 border-t border-border bg-background">
      {body && (
        <ResizeHandle
          label="Resize bottom panel"
          orientation="horizontal"
          value={height}
          min={minBottom}
          max={max}
          sign={-1}
          onSize={setStored}
          className="inset-x-0 -top-0.75 h-1.5"
        />
      )}
      <div className="flex h-8 items-center gap-0.5 px-2">{props.children}</div>
      {body && (
        <div data-testid="bottom-body" className="flex min-h-0 flex-col" style={{ height }}>
          {body}
        </div>
      )}
    </section>
  );
}

function ProblemsTable(props: { workflow: Workflow | null; problems: Problem[]; onOpen: (p: Problem) => void; onOpenPlugin?: (name: string) => void }) {
  const { problems } = props;
  return (
    <div role="table" aria-label="Problems" className="min-h-0 flex-1 overflow-auto border-t border-border text-xs">
      <div role="row" className="grid h-6 grid-cols-[20px_1fr_180px_90px] items-center gap-2 bg-muted px-3 text-2xs text-muted-foreground">
        <span role="columnheader" />
        <span role="columnheader">Message</span>
        <span role="columnheader">Where</span>
        <span role="columnheader">Line</span>
      </div>
      {problems.length === 0 && <p className="m-0 px-3 py-2 text-muted-foreground">No problems.</p>}
      {problems.map((p, i) => (
        <div
          key={i}
          role="row"
          tabIndex={0}
          // A secret without a value is used in this file or in a trigger that starts it (E32c2): its file opens.
          onClick={() => (p.secret ? openFile(p.file) : props.onOpen(p))}
          onKeyDown={(e) => e.key === "Enter" && (p.secret ? openFile(p.file) : props.onOpen(p))}
          className="grid min-h-7.5 cursor-pointer grid-cols-[20px_1fr_180px_90px] items-center gap-2 border-b border-border px-3 py-1 outline-none hover:bg-muted focus-visible:bg-accent focus-visible:text-accent-foreground"
        >
          <span role="cell" className={"font-bold " + (p.severity === "error" ? "text-destructive" : "text-warning")}>
            {p.severity === "error" ? "✖" : "⚠"}
          </span>
          <span role="cell">
            {p.message}
            <PluginLink message={p.message} onOpenPlugin={props.onOpenPlugin} />
            {p.secret && (
              <button
                type="button"
                className="ml-2 inline-flex h-6 cursor-pointer items-center rounded-md border border-input bg-background px-2 text-2xs font-medium hover:bg-muted"
                onClick={(e) => {
                  e.stopPropagation();
                  askSetSecret(p.secret!);
                }}
              >
                Set secret…
              </button>
            )}
          </span>
          <span role="cell" className="truncate font-mono text-2xs text-muted-foreground">
            {p.secret ? p.file : props.workflow ? where(props.workflow, p) : ""}
          </span>
          <span role="cell" className="font-mono text-2xs text-muted-foreground">
            {p.line ? `line ${p.line}${p.column ? `:${p.column}` : ""}` : ""}
          </span>
        </div>
      ))}
    </div>
  );
}

const chip: Record<string, { className: string; text: string }> = {
  running: { className: "bg-status-running/15 text-status-running", text: "Running" },
  succeeded: { className: "bg-status-success/15 text-status-success", text: "✔ Succeeded" },
  failed: { className: "bg-status-failed/15 text-status-failed", text: "✖ Failed" },
  cancelled: { className: "bg-muted text-muted-foreground", text: "■ Cancelled" },
};

const levelClass: Record<string, string> = {
  debug: "text-muted-foreground",
  info: "text-foreground",
  warn: "text-warning",
  error: "text-destructive",
};

/** The state of the run above its log; while it runs, its duration counts on (a timer of its own, not of the whole log). */
function LogStatus({ run }: { run: RunView }) {
  const [now, setNow] = useState(() => Date.now());
  const running = run.status === "running";
  useEffect(() => {
    if (!running) return;
    const t = setInterval(() => setNow(Date.now()), 200);
    return () => clearInterval(t);
  }, [running]);
  const c = chip[run.status];
  const ms = run.durationMs ?? (running ? Math.max(0, now - run.started) : undefined);
  return (
    <span data-testid="log-status" className={`inline-flex h-5.5 items-center gap-1.5 rounded-full px-2 text-2xs font-semibold ${c.className}`}>
      {running && <span className="runnel-spin block size-2.25 rounded-full border-2 border-current border-r-transparent" />}
      {c.text}
      {ms !== undefined ? ` · ${formatDuration(ms)}` : ""}
    </span>
  );
}

/** The log of the current or last run; it follows new lines while scrolled to the end. */
function LogView(props: {
  run: RunView | null;
  pipeline?: boolean;
  focus?: { actionId: string; seq: number } | null;
  onSelectAction: (id: string) => void;
}) {
  const { run, focus } = props;
  const [debug, setDebug] = useDebug();
  const box = useRef<HTMLDivElement>(null);
  const atEnd = useRef(true);
  const [highlight, setHighlight] = useState<number | null>(null);

  // The run of a mapping shows all lines of its pipeline, most of them debug (mockup S56b, state inner).
  const mapping = run?.history?.mapping;
  const lines = (run?.log ?? []).map((l, i) => ({ ...l, i })).filter((l) => debug || !!mapping || l.level !== "debug");
  useLayoutEffect(() => {
    if (atEnd.current && box.current) box.current.scrollTop = box.current.scrollHeight;
  }, [lines.length]);

  // "Show in log" from the properties panel: the first error of the action, else its first line.
  const showFocus = useEffectEvent((focus: { actionId: string }) => {
    if (!run) return;
    const of = run.log.map((l, i) => ({ ...l, i })).filter((l) => l.actionId === focus.actionId);
    const line = of.find((l) => l.level === "error") ?? of.find((l) => debug || l.level !== "debug") ?? of[0];
    if (!line) return;
    if (line.level === "debug" && !debug) setDebug(true);
    setHighlight(line.i);
    atEnd.current = false;
    requestAnimationFrame(() => box.current?.querySelector(`[data-line="${line.i}"]`)?.scrollIntoView({ block: "nearest" }));
  });
  useEffect(() => {
    if (focus) showFocus(focus);
  }, [focus]);

  if (!run) {
    return (
      <p className="m-0 border-t border-border px-3 py-2 text-xs text-muted-foreground">
        No run yet. Run the {props.pipeline ? "pipeline" : "workflow"} with ▶ Run ({keyHint("run")}).
      </p>
    );
  }
  return (
    <>
      <div className="flex h-7.5 shrink-0 items-center gap-2.5 border-t border-border px-3 text-xs text-muted-foreground">
        <LogStatus run={run} />
        <span className="truncate font-mono text-2xs" title={run.id}>
          {run.id.slice(0, 12)} · {run.workflow}
          {mapping ? ` in ${mapping.action} of ${mapping.run.slice(0, 12)}` : run.environment ? ` · ${run.environment}` : ""}
        </span>
        <span className="flex-1" />
        {mapping ? (
          <span className="text-2xs">Only the lines of this pipeline</span>
        ) : (
          <label className="inline-flex cursor-pointer items-center gap-1.5">
            <input type="checkbox" checked={debug} onChange={(e) => setDebug(e.target.checked)} className="size-3.5 accent-primary" />
            Debug
          </label>
        )}
      </div>
      <div
        ref={box}
        role="log"
        aria-label="Run log"
        onScroll={(e) => {
          const el = e.currentTarget;
          atEnd.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
        }}
        className="min-h-0 flex-1 overflow-auto border-t border-border font-mono text-2xs"
      >
        {lines.map((l) => (
          <div
            key={l.i}
            data-line={l.i}
            data-level={l.level}
            className={
              "grid min-h-6 grid-cols-[88px_60px_120px_1fr] items-center gap-2 px-3 " +
              (l.level === "error" ? "bg-danger-soft/70 " : "") +
              (highlight === l.i ? "outline outline-1 -outline-offset-1 outline-ring" : "")
            }
          >
            <span className="text-muted-foreground">{l.time.slice(11, 23)}</span>
            <span className={`font-semibold ${levelClass[l.level]}`}>
              {l.level === "error" ? "✖ " : l.level === "warn" ? "⚠ " : ""}
              {l.level.toUpperCase()}
            </span>
            {l.actionId ? (
              <button
                type="button"
                title={`Select ${l.actionId}`}
                onClick={() => props.onSelectAction(l.actionId!)}
                className="cursor-pointer justify-self-start truncate rounded-sm border-0 bg-accent px-1.25 font-mono text-2xs text-accent-foreground"
              >
                {l.actionId}
              </button>
            ) : (
              <span className="text-muted-foreground">—</span>
            )}
            <span className="py-0.5 whitespace-pre-wrap">{l.message}</span>
          </div>
        ))}
      </div>
    </>
  );
}

/** "Open plugin …" after a message about a plugin that cannot be used (mockup S52, state canvas). */
function PluginLink(props: { message: string; onOpenPlugin?: (name: string) => void }) {
  const plugin = props.onOpenPlugin ? pluginInMessage(props.message) : null;
  if (!plugin) return null;
  return (
    <button
      type="button"
      onClick={(e) => {
        e.stopPropagation();
        props.onOpenPlugin!(plugin.name);
      }}
      className="ml-2 cursor-pointer border-0 bg-transparent p-0 text-xs whitespace-nowrap text-primary underline underline-offset-2"
    >
      Open plugin {plugin.name}
    </button>
  );
}
