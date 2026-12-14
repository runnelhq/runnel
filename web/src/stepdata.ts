import { apiBase } from "./api";
import { APIError } from "./files";

/** An action with data in the last run started in the editor (GET /runs/{id}/steps, E23a). */
export interface StepSummary {
  actionId: string;
  type: string;
  runs: number;
  status: string;
  entries?: number;
  /** A composite action whose inner steps have data (GET /runs/{id}/steps?call=…, E44b4a). */
  calls?: boolean;
}

/** A call of a composite action in a run: its step, the execution (from 1) and the entry of forEach (0: none). */
export interface CallRef {
  action: string;
  run: number;
  entry: number;
}

/** The parameter call of the API: <action>:<run>[:<entry>] per level, levels separated by / (E44b4a). */
export const callParam = (chain: CallRef[]) => chain.map((c) => [c.action, Math.max(c.run, 1), ...(c.entry ? [c.entry] : [])].join(":")).join("/");

/** A place where the server cut the data to its limits (1 MB per step or entry). */
export interface Truncation {
  part: "input" | "row" | "output";
  path?: string;
  kind: "list" | "object" | "text";
  length: number;
  kept: number;
}

/** What one execution (or entry of forEach) of an action got and returned (GET /runs/{id}/steps/{action}). */
export interface StepData {
  runId: string;
  actionId: string;
  type: string;
  run: number;
  runs: number;
  status: string;
  reason?: string;
  durationMs: number;
  inputSources?: Record<string, string>;
  entry?: number;
  entryStatus?: string;
  attempts?: number;
  attemptErrors?: string[];
  row?: unknown;
  input?: Record<string, unknown>;
  secrets?: string[];
  connection?: { name: string; type: string; with: Record<string, unknown>; secrets?: string[] };
  output?: unknown;
  error?: string;
  truncated?: Truncation[];
  dropped?: boolean;
  entries?: { index: number; status: string }[];
  /** Index of the link that started this execution (links[i]); missing at the start, when skipped and after a join timed out. */
  startedBy?: number;
}

export async function getJSON<T>(path: string): Promise<T> {
  const res = await fetch(apiBase + path, { headers: { Accept: "application/json" } });
  if (!res.ok) {
    const body = (await res.json().catch(() => ({}))) as { error?: string };
    throw new APIError(body.error ?? `${res.status} ${res.statusText}`, res.status);
  }
  return (await res.json()) as T;
}

/** The actions with data of a run; null when the server keeps no data for it (404). */
export async function fetchSteps(runId: string, call: CallRef[] = []): Promise<StepSummary[] | null> {
  const qs = call.length > 0 ? `?call=${encodeURIComponent(callParam(call))}` : "";
  try {
    return (await getJSON<{ steps: StepSummary[] }>(`/runs/${encodeURIComponent(runId)}/steps${qs}`)).steps ?? [];
  } catch (e) {
    if (e instanceof APIError && e.status === 404) return null;
    throw e;
  }
}

export function fetchStep(runId: string, action: string, run?: number, entry?: number, call: CallRef[] = []): Promise<StepData> {
  const q = new URLSearchParams();
  if (run) q.set("run", String(run));
  if (entry) q.set("entry", String(entry));
  if (call.length > 0) q.set("call", callParam(call));
  const qs = q.toString();
  return getJSON<StepData>(`/runs/${encodeURIComponent(runId)}/steps/${encodeURIComponent(action)}${qs ? `?${qs}` : ""}`);
}

const namePattern = /^[A-Za-z_][A-Za-z0-9_]*$/;

/** Appends a key or index to a path as expressions write it: items[0].name, headers["content-type"]. */
export function keyPath(path: string, key: string | number): string {
  if (typeof key === "number") return `${path}[${key}]`;
  if (!namePattern.test(key)) return `${path}[${JSON.stringify(key)}]`;
  return path ? `${path}.${key}` : key;
}

/** A path relative to a value (as keyPath builds it) below base. */
export const joinPath = (base: string, rel: string) => (!rel ? base : !base ? rel : rel.startsWith("[") ? base + rel : `${base}.${rel}`);

/** Type of a value as the tree shows it. */
export function typeOf(v: unknown): string {
  if (v === null || v === undefined) return "null";
  if (Array.isArray(v)) return "list";
  if (typeof v === "object") return "object";
  if (typeof v === "number") return Number.isInteger(v) ? "integer" : "number";
  return typeof v === "boolean" ? "boolean" : "string";
}

export const plural = (n: number, one: string, many = one + "s") => `${n.toLocaleString("en-US")} ${n === 1 ? one : many}`;
