import { useLoad } from "./load";
import { request } from "./request";
import type { ActionStatus, Counts, LogLine, MappingRun, RunStatus } from "./runtypes";

/**
 * The runs of the project from the run history (ADR 0026) for the list of runs (mockup
 * S26d): GET /runs with filters and pages, GET /runs/{id} for the details.
 */

/** The tab with the list of runs; ":" cannot be in the path of a file of the project. */
export const runsTab = ":runs";
/** The tab with the state between runs (S165). */
export const stateTab = ":state";
/** The tabs that are no files. */
export const isToolTab = (path: string | null) => path === runsTab || path === stateTab;

/** A run as GET /runs lists it (runs.Run). */
export interface RunInfo {
  id: string;
  path: string;
  kind: "workflow" | "pipeline";
  /** Name of the workflow or pipeline. */
  name: string;
  /** cron:<name>, http:<name>, cli, error …; missing for runs started in the editor. */
  trigger?: string;
  /**
   * The run this one belongs to: for the error workflow (trigger error), the failed run it reports (ADR 0027);
   * for an after trigger (after:<name>), the run whose end started it (ADR 0035).
   */
  parent?: string;
  client?: string;
  environment?: string;
  params?: Record<string, string>;
  status: RunStatus;
  startedAt: string;
  finishedAt?: string;
  durationMs: number;
  error?: string;
  /** Pipelines: records per link (index in links). */
  linkRows?: number[];
}

/** A run with its actions and log (GET /runs/{id}). */
export interface RunDetail extends RunInfo {
  actions: { id: string; type: string; status: ActionStatus; durationMs?: number; error?: string; runs: number; counts?: Counts; finishedAt?: string; mapping?: MappingRun }[];
  log: LogLine[];
  logTruncated?: boolean;
}

/** Filters of the list; trigger "editor" selects the runs without trigger (S26e1). */
export interface RunFilter {
  status?: RunStatus;
  path?: string;
  trigger?: string;
  /** The runs that belong to this run, e.g. the run of the error workflow of a failed run (S72b). */
  parent?: string;
}

/** Runs per page, as the server lists them by default (runs.DefaultList). */
export const runsPage = 200;

export async function fetchRuns(filter: RunFilter, before?: string, limit = runsPage): Promise<RunInfo[]> {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries({ ...filter, before, limit: String(limit) })) if (v) q.set(k, v);
  return (await request<{ runs?: RunInfo[] }>(`/runs?${q}`)).runs ?? [];
}

/**
 * The runs loaded before that follow the new first page (after "load older"), so that they stay
 * when a run starts or ends. None if they do not join up with the page, or if one of them was
 * still running: its status may have changed.
 */
export function olderRuns(loaded: RunInfo[], page: RunInfo[]): RunInfo[] {
  const last = page[page.length - 1];
  const at = last ? loaded.findIndex((r) => r.id === last.id) : -1;
  const older = at < 0 ? [] : loaded.slice(at + 1);
  return older.some((r) => r.status === "running") ? [] : older;
}

export const fetchRun = (id: string) => request<RunDetail>(`/runs/${encodeURIComponent(id)}`);

/** The number of running runs of the project for the header. */
export function useRunningCount(): number {
  return useLoad("", () => fetchRuns({ status: "running" }), { on: ["server", "runs"] }).data?.length ?? 0;
}

const pad = (n: number) => String(n).padStart(2, "0");

/** "Today · Tue 24 Nov 2026", "Yesterday · Mon 23 Nov 2026", "Sun 22 Nov 2026": the day of a run in local time. */
export function dayLabel(iso: string, now = new Date()): string {
  const d = new Date(iso);
  const day = d.toLocaleDateString("en-GB", { weekday: "short", day: "numeric", month: "short", year: "numeric" }).replace(",", "");
  const start = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const diff = Math.round((start(now) - start(d)) / 86_400_000);
  return diff === 0 ? `Today · ${day}` : diff === 1 ? `Yesterday · ${day}` : day;
}

/** "22:12:47" in local time. */
export const timeOf = (iso: string) => {
  const d = new Date(iso);
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
};

/** The trigger of the runs of the error workflow (ADR 0027). */
export const errorTrigger = "error";

/** How the trigger of a run is shown: "Editor", "runnel run", "Error workflow" or "cron:nightly". */
export const triggerLabel = (trigger?: string) =>
  !trigger ? "Editor" : trigger === "cli" ? "runnel run" : trigger === errorTrigger ? "Error workflow" : trigger;

/** A run in a link between runs: "hello.workflow.yaml · 01KF3Q8Z…". */
export const runLabel = (run: { id: string; path: string }) => `${run.path.slice(run.path.lastIndexOf("/") + 1)} · ${run.id.slice(0, 10)}…`;
