import { useCallback, useEffect, useRef, useState } from "react";
import { apiBase } from "./api";
import { APIError } from "./files";
import { fetchRun, type RunDetail } from "./runs";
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

/** What a run shows of its actions once it has ended: those that never started were skipped. */
function endedActions(actions: Record<string, ActionRun>): Record<string, ActionRun> {
  return Object.fromEntries(
    Object.entries(actions).map(([k, a]) => [
      k,
      a.status === "pending" || a.status === "waiting" || a.status === "running" ? { ...a, status: a.status === "running" ? "cancelled" : "skipped" } : a,
    ]),
  );
}

/** An ended run as the server stored it. */
export function storedRun(d: RunDetail, signature: string, history?: RunView["history"]): RunView {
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
  return {
    id: d.id,
    kind: d.kind,
    workflow: d.name,
    environment: d.environment ?? "",
    status: d.status,
    started: Date.parse(d.startedAt),
    durationMs: d.durationMs,
    error: d.error,
    actions,
    linkRows: Object.fromEntries((d.linkRows ?? []).map((n, i) => [i, n])),
    // Stored times leave out trailing zeros (RFC 3339): the log shows them with milliseconds.
    log: d.log.map((l) => ({ ...l, time: new Date(l.time).toISOString() })),
    signature,
    history,
  };
}

/** How long to wait before the server is asked again for a run whose events were lost. */
const askAgain = 10_000;

/** The run a tab follows. */
interface Followed {
  id: string;
  signature: string;
  history?: RunView["history"];
  /** Number of the last event received: following again goes on after it. */
  last: string;
  /** The stream was open before: whatever was missed meanwhile is asked for. */
  opened: boolean;
  /** Events were lost (reset): the stored run replaces what was put together from them. */
  gap: boolean;
  ended: boolean;
}

/**
 * useRun starts runs of a workflow or pipeline file and follows the last one via the event stream
 * (filtered by run, from its first event on). Only the active tab keeps its stream open: a browser
 * allows six connections to the server, and further tabs with a run would block every other request.
 */
export function useRun(path: string, active: boolean) {
  const [run, setRun] = useState<RunView | null>(null);
  const source = useRef<EventSource | null>(null);
  const followed = useRef<Followed | null>(null);
  const activeRef = useRef(active);

  // Every event adds its lines to the log (oldest lines are dropped beyond maxLogLines).
  const connect = useCallback((f: Followed) => {
    source.current?.close();
    const es = new EventSource(`${apiBase}/events?run=${encodeURIComponent(f.id)}&since=${f.last}`);
    source.current = es;
    const current = () => followed.current === f && !f.ended;
    const end = () => {
      f.ended = true;
      if (source.current === es) es.close();
    };
    const ask = (): Promise<void> =>
      fetchRun(f.id).then(
        (d) => {
          if (followed.current !== f || (f.ended && !f.gap)) return;
          if (d.status === "running") {
            // After a crash of the server, the run history names the run failed only after a while.
            if (f.gap && es.readyState !== EventSource.CLOSED) setTimeout(() => es.readyState !== EventSource.CLOSED && void ask(), askAgain);
            return;
          }
          f.gap = false;
          end();
          setRun(storedRun(d, f.signature, f.history));
        },
        (err: unknown) => {
          // Without a run history, a restarted server does not know the run; otherwise the next connection asks again.
          if (!current() || !(err instanceof APIError) || err.status !== 404) return;
          end();
          setRun((r) => (r && r.id === f.id ? { ...r, status: "cancelled", error: "The server no longer knows this run. It was probably restarted.", actions: endedActions(r.actions) } : r));
        },
      );
    es.onopen = () => {
      if (f.opened && current()) void ask();
      f.opened = true;
    };
    es.addEventListener("reset", () => {
      f.gap = true;
      void ask();
    });
    const update = (ev: RunEvent, change: (r: RunView) => RunView) =>
      setRun((r) => {
        if (!r || r.id !== f.id) return r;
        const next = change(r);
        const log = [...next.log, ...logLines(ev, next)];
        return { ...next, log: log.length > maxLogLines ? log.slice(-maxLogLines) : log };
      });
    const action = (ev: RunEvent, a: Partial<ActionRun>) =>
      update(ev, (r) => ({ ...r, actions: { ...r.actions, [ev.actionId!]: { ...r.actions[ev.actionId!], ...a } as ActionRun } }));
    const on = (kind: string, handle: (ev: RunEvent) => void) =>
      es.addEventListener(kind, (e) => {
        if (!current()) return;
        const m = e as MessageEvent<string>;
        if (m.lastEventId) f.last = m.lastEventId;
        handle(JSON.parse(m.data) as RunEvent);
      });
    on("run.started", (ev) => update(ev, (r) => r));
    on("log", (ev) => update(ev, (r) => r));
    on("action.waiting", (ev) => action(ev, { status: "waiting" }));
    on("action.started", (ev) => action(ev, { status: "running", started: Date.parse(ev.time), durationMs: undefined, error: undefined }));
    on("action.finished", (ev) => {
      if (ev.linkRows) {
        const rows = Object.fromEntries(Object.entries(ev.linkRows).map(([k, v]) => [Number(k), v]));
        setRun((r) => (r && r.id === f.id ? { ...r, linkRows: { ...r.linkRows, ...rows } } : r));
      }
      action(ev, { status: (ev.status as ActionStatus) ?? "succeeded", durationMs: ev.durationMs ?? 0, error: ev.error, counts: ev.counts, mapping: ev.mapping, finished: Date.parse(ev.time) });
    });
    on("action.skipped", (ev) => action(ev, { status: "skipped", reason: ev.message, finished: Date.parse(ev.time) }));
    on("run.finished", (ev) => {
      end();
      update(ev, (r) => ({ ...r, status: (ev.status as RunStatus) ?? "succeeded", durationMs: ev.durationMs, error: ev.error, actions: endedActions(r.actions) }));
      if (f.gap) void ask();
    });
  }, []);

  useEffect(() => {
    activeRef.current = active;
    const f = followed.current;
    if (active && f && !f.ended) connect(f);
    return () => source.current?.close();
  }, [active, connect]);

  const follow = useCallback(
    (id: string, workflow: Workflow, meta: { environment: string; started: number; history?: RunView["history"] }) => {
      const actions: Record<string, ActionRun> = {};
      for (const a of workflow.actions ?? []) actions[a.id] = { status: "pending" };
      const signature = structureSignature(workflow);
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
        signature,
        history: meta.history,
      });
      source.current?.close();
      followed.current = { id, signature, history: meta.history, last: "0", opened: false, gap: false, ended: false };
      if (activeRef.current) connect(followed.current);
    },
    [connect],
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
      if (d.status === "running") return follow(d.id, workflow, { environment: d.environment ?? "", started: Date.parse(d.startedAt), history });
      source.current?.close();
      followed.current = null;
      setRun(storedRun(d, structureSignature(workflow), history));
    },
    [follow],
  );

  /** Hides the status of the run shown (× of a run from the history). */
  const hide = useCallback(() => {
    source.current?.close();
    followed.current = null;
    setRun(null);
  }, []);


  const cancel = useCallback(async () => {
    if (!run || run.status !== "running") return;
    const res = await fetch(`${apiBase}/runs/${encodeURIComponent(run.id)}/cancel`, { method: "POST" });
    if (res.ok || res.status === 409) return; // 409: it has just finished
    const body = (await res.json().catch(() => ({}))) as { error?: string };
    throw new Error(body.error ?? `${res.status} ${res.statusText}`);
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
