import { useCallback, useEffect, useRef, useState } from "react";
import { apiBase } from "./api";
import { APIError } from "./files";
import type { RunDetail } from "./runs";
import type { ActionStatus, Counts, LogLine, MappingRun, RunStatus } from "./runtypes";
import type { Problem, Workflow } from "./workflow";

export interface ActionRun {
  status: ActionStatus;
  /** Start time in milliseconds (for the time shown while running). */
  started?: number;
  durationMs?: number;
  error?: string;
  /** Pipelines: records read, written and passed to error links, once the transform has finished. */
  counts?: Counts;
  /** A mapping: the run of its pipeline (S56c2). */
  mapping?: MappingRun;
  /** When it finished or was skipped, in milliseconds (tells a link that fired after a skip, mockup E26). */
  finished?: number;
  /** Skipped: the reason of the engine, e.g. "join allSucceeded: an incoming link did not fire" (runs started in the editor). */
  reason?: string;
}

/** The reason of the engine for an action with join allSucceeded skipped by a link that did not fire (K3). */
export const allSucceededSkip = "join allSucceeded: an incoming link did not fire";

/** Lines kept per run in the browser (like the server, docs/dev/API.md). */
export const maxLogLines = 5000;

/** A run of the open workflow as the canvas shows it (mockup E8). */
export interface RunView {
  id: string;
  /** A run of a workflow or of a pipeline (S25a3). */
  kind: "workflow" | "pipeline";
  /** Name of the workflow or pipeline. */
  workflow: string;
  environment: string;
  status: RunStatus;
  started: number;
  durationMs?: number;
  error?: string;
  actions: Record<string, ActionRun>;
  /** Pipelines: records per link index, once the transform before it has finished. */
  linkRows: Record<number, number>;
  log: LogLine[];
  /** Actions and links when the run started; the status is hidden once they change (decision for mockup E8). */
  signature: string;
  /**
   * Set for a run opened from the run history (S26e2): its status stays shown when the file
   * changes; the canvas names actions that were not in the run.
   */
  history?: { trigger?: string; params?: Record<string, string>; mapping?: MappingOf };
}

/** The run of a pipeline shown as the mapping it ran in (mockup S56b, state inner): the run, file and transform of the caller. */
export interface MappingOf {
  run: string;
  path: string;
  action: string;
}

/** Event of the live stream (GET /events). */
interface RunEvent {
  kind: string;
  time: string;
  actionId?: string;
  actionType?: string;
  level?: LogLine["level"];
  message?: string;
  status?: string;
  durationMs?: number;
  error?: string;
  outputs?: Record<string, unknown>;
  counts?: Counts;
  linkRows?: Record<string, number>;
  mapping?: MappingRun;
}

/** "read 4, written 3, errors 1", like runnel run. */
export function countsText(c: Counts): string {
  return `read ${c.read}, written ${c.written}${c.errors ? `, errors ${c.errors}` : ""}${c.info ? `, lookup ${c.info}` : ""}`;
}

/** The log lines of an event, worded like the CLI (internal/cli/run.go). */
function logLines(ev: RunEvent, run: RunView): LogLine[] {
  const at = (level: LogLine["level"], message: string, actionId = ev.actionId): LogLine => ({ time: ev.time, level, actionId, message });
  const took = formatDuration(ev.durationMs ?? 0);
  switch (ev.kind) {
    case "run.started":
      return [at("info", `${run.kind} "${run.workflow}" started${run.environment ? ` (environment ${run.environment})` : ""}`)];
    case "action.started":
      return [at("debug", `started (${ev.actionType ?? ""})`)];
    case "action.waiting":
      return [at("debug", ev.message ?? "waiting")];
    case "action.skipped":
      return [at("debug", `skipped (${ev.message || "no incoming link applies"})`)];
    case "log":
      return [at(ev.level ?? "info", ev.message ?? "")];
    case "action.finished": {
      const counts = ev.counts ? ` (${countsText(ev.counts)})` : "";
      if (ev.status === "cancelled") return [at("warn", `cancelled after ${took}${counts}`)];
      if (ev.error) return [at("error", `failed after ${took}: ${ev.error}${counts}`)];
      if (ev.counts) return [at("debug", `${countsText(ev.counts)} in ${took}`)];
      return [at("debug", `${ev.status ?? "succeeded"} in ${took}`)];
    }
    case "run.finished": {
      const outputs = Object.entries(ev.outputs ?? {}).map(([k, v]) =>
        at("info", `output ${k} = ${typeof v === "string" ? v : JSON.stringify(v)}`, undefined),
      );
      const name = `${run.kind} "${run.workflow}"`;
      if (ev.status === "cancelled") return [...outputs, at("warn", `${name} cancelled after ${took}`, undefined)];
      if (ev.status === "failed") return [...outputs, at("error", `${name} failed after ${took}: ${ev.error ?? ""}`, undefined)];
      return [...outputs, at("info", `${name} succeeded in ${took}`, undefined)];
    }
  }
  return [];
}

/** The parts of a workflow a run status belongs to: actions and links, not their positions. */
export function structureSignature(wf: Workflow): string {
  return JSON.stringify([
    (wf.actions ?? []).map((a) => [a.id, a.type]),
    (wf.links ?? []).map((l) => [l.from, l.to, l.when ?? "", !!l.loop, !!l.disabled, l.type ?? ""]),
  ]);
}

/** Values of the run dialog, remembered per workflow in the browser (decision for mockup E8). */
export interface RunSettings {
  environment: string;
  params: Record<string, string>;
}

const settingsKey = (path: string) => `runnel.run:${path}`;

export function loadRunSettings(path: string): RunSettings | null {
  try {
    const raw = localStorage.getItem(settingsKey(path));
    return raw ? (JSON.parse(raw) as RunSettings) : null;
  } catch {
    return null;
  }
}

export function saveRunSettings(path: string, s: RunSettings) {
  try {
    localStorage.setItem(settingsKey(path), JSON.stringify(s));
  } catch {
    // storage not available: the values are asked again next time
  }
}

/** Error when a run cannot start; problems are set when the workflow has errors (422). */
export class StartError extends APIError {
  constructor(
    message: string,
    status: number,
    readonly problems: Problem[] = [],
  ) {
    super(message, status);
  }
}

/**
 * useRun starts runs of a workflow or pipeline file and follows the last one via the event stream
 * (filtered by run, from its first event on).
 */
export function useRun(path: string) {
  const [run, setRun] = useState<RunView | null>(null);
  const source = useRef<EventSource | null>(null);
  useEffect(() => () => source.current?.close(), []);

  // Follows a run from its first event on (filtered by run); every event adds its lines to the log.
  const follow = useCallback(
    (id: string, workflow: Workflow, meta: { environment: string; started: number; history?: RunView["history"] }) => {
      const actions: Record<string, ActionRun> = {};
      for (const a of workflow.actions ?? []) actions[a.id] = { status: "pending" };
      setRun({
        id,
        kind: workflow.kind ?? "workflow",
        workflow: workflow.name,
        linkRows: {},
        log: [],
        environment: meta.environment,
        status: "running",
        started: meta.started,
        actions,
        signature: structureSignature(workflow),
        history: meta.history,
      });
      source.current?.close();
      const es = new EventSource(`${apiBase}/events?run=${encodeURIComponent(id)}&since=0`);
      source.current = es;
      // Every event adds its lines to the log (oldest lines are dropped beyond maxLogLines).
      const update = (ev: RunEvent, f: (r: RunView) => RunView) =>
        setRun((r) => {
          if (!r || r.id !== id) return r;
          const next = f(r);
          const log = [...next.log, ...logLines(ev, next)];
          return { ...next, log: log.length > maxLogLines ? log.slice(-maxLogLines) : log };
        });
      const action = (ev: RunEvent, a: Partial<ActionRun>) =>
        update(ev, (r) => ({ ...r, actions: { ...r.actions, [ev.actionId!]: { ...r.actions[ev.actionId!], ...a } as ActionRun } }));
      const on = (kind: string, f: (ev: RunEvent) => void) =>
        es.addEventListener(kind, (e) => f(JSON.parse((e as MessageEvent).data as string) as RunEvent));
      on("run.started", (ev) => update(ev, (r) => r));
      on("log", (ev) => update(ev, (r) => r));
      on("action.waiting", (ev) => action(ev, { status: "waiting" }));
      on("action.started", (ev) => action(ev, { status: "running", started: Date.parse(ev.time), durationMs: undefined, error: undefined }));
      on("action.finished", (ev) => {
        if (ev.linkRows) {
          const rows = Object.fromEntries(Object.entries(ev.linkRows).map(([k, v]) => [Number(k), v]));
          setRun((r) => (r && r.id === id ? { ...r, linkRows: { ...r.linkRows, ...rows } } : r));
        }
        action(ev, { status: (ev.status as ActionStatus) ?? "succeeded", durationMs: ev.durationMs ?? 0, error: ev.error, counts: ev.counts, mapping: ev.mapping, finished: Date.parse(ev.time) });
      });
      on("action.skipped", (ev) => action(ev, { status: "skipped", reason: ev.message, finished: Date.parse(ev.time) }));
      on("run.finished", (ev) => {
        es.close();
        update(ev, (r) => ({
          ...r,
          status: (ev.status as RunStatus) ?? "succeeded",
          durationMs: ev.durationMs,
          error: ev.error,
          // Actions that never started were skipped.
          actions: Object.fromEntries(
            Object.entries(r.actions).map(([k, a]) => [
              k,
              a.status === "pending" || a.status === "waiting" || a.status === "running"
                ? { ...a, status: a.status === "running" ? "cancelled" : "skipped" }
                : a,
            ]),
          ),
        }));
      });
    },
    [],
  );

  const start = useCallback(
    async (settings: RunSettings, workflow: Workflow) => {
      const params = Object.fromEntries(Object.entries(settings.params).filter(([, v]) => v !== ""));
      const res = await fetch(`${apiBase}/runs`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ path, environment: settings.environment || undefined, params }),
      });
      // A body that is no JSON (e.g. a proxy in between) gives the status instead of a parse error.
      const body = (await res.json().catch(() => ({}))) as { id?: string; environment?: string; error?: string; problems?: Problem[] };
      if (!res.ok || !body.id) {
        throw new StartError(body.error ?? `${res.status} ${res.statusText}`, res.status, body.problems);
      }
      const id = body.id;
      follow(id, workflow, { environment: body.environment ?? settings.environment, started: Date.now() });
      return id;
    },
    [path, follow],
  );

  /** Shows a run of the run history (S26e2): an ended one as it is stored, a running one followed live. */
  const show = useCallback(
    (d: RunDetail, workflow: Workflow, mapping?: MappingOf) => {
      const history = { trigger: d.trigger, params: d.params, mapping };
      const meta = { environment: d.environment ?? "", started: Date.parse(d.startedAt), history };
      if (d.status === "running") return follow(d.id, workflow, meta);
      source.current?.close();
      const actions: Record<string, ActionRun> = {};
      for (const a of d.actions) {
        const ran = a.status === "succeeded" || a.status === "failed" || a.status === "cancelled";
        actions[a.id] = {
          status: a.status,
          durationMs: ran ? (a.durationMs ?? 0) : undefined,
          error: a.error,
          counts: a.counts,
          mapping: a.mapping,
          finished: a.finishedAt ? Date.parse(a.finishedAt) : undefined,
        };
      }
      setRun({
        id: d.id,
        kind: d.kind,
        workflow: d.name,
        environment: meta.environment,
        status: d.status,
        started: meta.started,
        durationMs: d.durationMs,
        error: d.error,
        actions,
        linkRows: Object.fromEntries((d.linkRows ?? []).map((n, i) => [i, n])),
        // Stored times leave out trailing zeros (RFC 3339): the log shows them with milliseconds.
        log: d.log.map((l) => ({ ...l, time: new Date(l.time).toISOString() })),
        signature: structureSignature(workflow),
        history,
      });
    },
    [follow],
  );

  /** Hides the status of the run shown (× of a run from the history). */
  const hide = useCallback(() => {
    source.current?.close();
    setRun(null);
  }, []);


  const cancel = useCallback(async () => {
    if (!run || run.status !== "running") return;
    await fetch(`${apiBase}/runs/${encodeURIComponent(run.id)}/cancel`, { method: "POST" });
  }, [run]);

  return { run, start, cancel, show, hide };
}

/** "1.4 s", "2 min 5 s". */
export function formatDuration(ms: number): string {
  if (ms < 50) return "0 s";
  if (ms < 60_000) return `${(ms / 1000).toFixed(ms < 10_000 ? 1 : 0)} s`;
  const s = Math.round(ms / 1000);
  return `${Math.floor(s / 60)} min ${s % 60} s`;
}
