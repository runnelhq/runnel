import { createContext } from "react";
import { apiBase } from "./api";
import { APIError } from "./files";
import { tokens } from "./expressions";
import type { LinkPart } from "./links";
import type { RunView } from "./run";
import type { StepSummary } from "./stepdata";
import { keyPath } from "./stepdata";
import type { TransformSchemas, Workflow } from "./workflow";

/** The field an expression belongs to (POST /expressions/eval, E25a): an action or transform and its key, or a link. */
export interface TryField {
  action?: string;
  link?: number;
  key: string;
}

export interface TryError {
  kind: "syntax" | "runtime";
  message: string;
  /** In the text after ${…}, from 1, in characters. */
  line: number;
  column: number;
  empty?: string;
  keys?: string[];
  suggestion?: string;
}

export interface TryWarning {
  kind: "truncated" | "dropped" | "notRun" | "secret" | "env" | "result";
  message: string;
  path?: string;
}

export interface TryResult {
  value?: unknown;
  type?: string;
  size?: number;
  truncated?: boolean;
  keepsType: boolean;
  afterVariables?: string;
  parts?: LinkPart[];
  error?: TryError;
  warnings?: TryWarning[];
  context?: Record<string, unknown>;
}

export interface TryRequest {
  expression: string;
  file: { path: string };
  field?: { action?: string; transform?: string; link?: number; key?: string; forEach?: boolean };
  environment?: string;
  context: { source: "run"; runId: string; entry?: number } | { source: "data"; data: unknown };
  includeContext?: boolean;
}

/** Evaluates an expression on the server (internal endpoint of E25a); nothing is kept there. */
export async function tryExpression(req: TryRequest, signal?: AbortSignal): Promise<TryResult> {
  const res = await fetch(apiBase + "/expressions/eval", {
    method: "POST",
    headers: { "Content-Type": "application/json", Accept: "application/json" },
    body: JSON.stringify(req),
    signal,
  });
  if (!res.ok) {
    const body = (await res.json().catch(() => ({}))) as { error?: string };
    throw new APIError(body.error ?? `${res.status} ${res.statusText}`, res.status);
  }
  return (await res.json()) as TryResult;
}

/** What the file view gives the expression editor for "Try it" (mockup E25). */
export interface TrySource {
  path: string;
  kind: "workflow" | "pipeline";
  workflow: Workflow;
  schemas?: Record<string, TransformSchemas>;
  /** The last run started in the editor, while it runs or with its data kept; null before. */
  run: RunView | null;
  /** The steps with data of that run; null when the server keeps none. */
  steps: StepSummary[] | null;
  /** Environment for ${…} with own data: that of the last run settings. */
  environment: string;
  onRun: () => void;
}

export const TryContext = createContext<TrySource | null>(null);

// ---------- Positions ----------

/** The offset (UTF-16) of a line and column (characters, from 1) in text. */
export function offsetAt(text: string, line: number, column: number): number {
  let l = 1;
  let c = 1;
  let i = 0;
  while (i < text.length && (l < line || c < column)) {
    if (text[i] === "\n") {
      if (l === line) break;
      l++;
      c = 1;
    } else c++;
    i += (text.codePointAt(i) ?? 0) > 0xffff ? 2 : 1;
  }
  return i;
}

const refPattern = /\$?\$\{[^}]*\}/g;

/**
 * Where an offset of the text after ${…} is in the original: the texts between the references
 * are the same in both. null when it is in the value of a reference.
 */
export function toOriginal(original: string, after: string, at: number): number | null {
  const refs = [...original.matchAll(refPattern)];
  let o = 0;
  let a = 0;
  for (let k = 0; k < refs.length; k++) {
    const start = refs[k].index;
    const ref = refs[k][0];
    if (at < a + start - o) return o + (at - a);
    a += start - o;
    let len: number;
    if (ref.startsWith("$$")) len = ref.length - 1;
    else {
      const next = original.slice(start + ref.length, k + 1 < refs.length ? refs[k + 1].index : original.length);
      const found = k + 1 === refs.length ? after.length - next.length : next ? after.indexOf(next, a) : a;
      len = Math.max(0, found - a);
    }
    if (at < a + len) return ref.startsWith("$$") ? start + 1 + (at - a) : null;
    a += len;
    o = start + ref.length;
  }
  return o + (at - a);
}

/** The opening bracket of a call that is not closed in the expression {{ … }} around at, if any. */
export function unclosed(text: string, at: number): number | null {
  const x = tokens(text).find((t) => t.kind === "expr" && t.from <= at && at <= t.to);
  if (!x) return null;
  const open: number[] = [];
  let quote = "";
  for (let i = x.from; i < Math.min(x.to, text.length); i++) {
    const ch = text[i];
    if (quote) {
      if (ch === quote) quote = "";
    } else if (ch === "'" || ch === '"' || ch === "`") quote = ch;
    else if (ch === "(") open.push(i);
    else if (ch === ")") open.pop();
  }
  return open.length > 0 ? open[0] : null;
}

/** The word (a name) at an offset, else the character there. */
export function wordAt(text: string, at: number): [number, number] {
  const m = /^[A-Za-z_]\w*|^\}\}/.exec(text.slice(at));
  return [at, at + Math.max(1, m?.[0].length ?? 1)];
}

// ---------- Used values ----------

const pathRe = /(?<![\w.$])(params|vars|env|run|results|result|row|record|request)((?:\??\.[A-Za-z_]\w*|\[\d+\]|\[(?:"[^"]*"|'[^']*')\])*)/g;
const stepRe = /\??\.([A-Za-z_]\w*)|\[(\d+)\]|\[(?:"([^"]*)"|'([^']*)')\]/g;

/**
 * The values of the test data an expression reads: for each path in its {{ … }}, the deepest
 * part that is in the data (a missing key marks the value it was looked up in).
 */
export function usedPaths(text: string, data: Record<string, unknown> | null | undefined): Set<string> {
  const out = new Set<string>();
  if (!data) return out;
  for (const x of tokens(text).filter((t) => t.kind === "expr")) {
    for (const m of text.slice(x.from, x.to).matchAll(pathRe)) {
      if (!(m[1] in data)) continue;
      let cur: unknown = data[m[1]];
      let path = m[1];
      for (const s of m[2].matchAll(stepRe)) {
        const key: string | number = s[2] !== undefined ? Number(s[2]) : (s[1] ?? s[3] ?? s[4]);
        if (cur === null || typeof cur !== "object" || !(key in cur)) break;
        cur = (cur as Record<string | number, unknown>)[key];
        path = keyPath(path, key);
      }
      out.add(path);
    }
  }
  return out;
}

/** The paths above the given ones, to open them in the tree. */
export function ancestors(paths: Iterable<string>): string[] {
  const out = new Set<string>();
  for (const p of paths) {
    for (const m of p.matchAll(/[.[]/g)) out.add(p.slice(0, m.index));
  }
  return [...out];
}

// ---------- Own data ----------

/** An example value of a type of a field or parameter (string, int, decimal, float, bool, date, datetime, json). */
function sample(type?: string): unknown {
  switch (type) {
    case "int":
      return 1;
    case "decimal":
    case "float":
      return 1.5;
    case "bool":
      return true;
    case "date":
      return "2026-01-31";
    case "datetime":
      return "2026-01-31T08:00:00Z";
    case "json":
      return {};
    default:
      return "text";
  }
}

function paramValue(type: string | undefined, def: string | undefined): unknown {
  if (def === undefined || def === "") return !type || type === "string" ? "" : sample(type);
  if (type === "int" || type === "decimal" || type === "float") return Number.isNaN(Number(def)) ? def : Number(def);
  if (type === "bool") return def === "true" ? true : def === "false" ? false : def;
  return def;
}

/**
 * The data own data starts with (mockup E25, state own): the parameters with their defaults,
 * in link conditions the fields of result, with forEach an empty row; in pipelines a record
 * with the fields of the input of the transform and an example value per type.
 */
export function ownDefaults(src: TrySource, field?: TryField): Record<string, unknown> {
  const params = Object.fromEntries((src.workflow.parameters ?? []).map((p) => [p.name, paramValue(p.type, p.default)]));
  if (src.kind === "pipeline") {
    const fields = (field?.action && src.schemas?.[field.action]?.input?.fields) || [];
    return { params, record: Object.fromEntries(fields.map((f) => [f.name, sample(f.type)])) };
  }
  const out: Record<string, unknown> = { params };
  if (field?.link !== undefined) out.result = { success: true, status: "succeeded", output: {} };
  if (hasForEach(src, field)) out.row = {};
  return out;
}

/** Whether the field gets row: an action with forEach, except in its field forEach. */
export const hasForEach = (src: TrySource, field?: TryField) =>
  src.kind === "workflow" && !!field?.action && field.key !== "forEach" && !!src.workflow.actions?.find((a) => a.id === field.action)?.forEach;

/** The names own data may have (as the server checks them). */
export function ownNames(src: TrySource, field?: TryField): string[] {
  if (src.kind === "pipeline") return ["record", "vars", "params", "env", "run"];
  return ["params", "vars", "env", "run", "result", "results", "request", ...(hasForEach(src, field) ? ["row"] : [])];
}

/** Own data is kept in this browser tab only (decision of the maintainer for mockup E25). */
const ownKey = (path: string, id: string) => `runnel.try:${path}|${id}`;

export function loadOwn(path: string, id: string): string | null {
  try {
    return sessionStorage.getItem(ownKey(path, id));
  } catch {
    return null;
  }
}

export function saveOwn(path: string, id: string, text: string | null) {
  try {
    if (text === null) sessionStorage.removeItem(ownKey(path, id));
    else sessionStorage.setItem(ownKey(path, id), text);
  } catch {
    // storage not available: the data lasts while the editor is open
  }
}

const openKey = "runnel.try.open";

/** Whether "Try it" is open: open at first, then as the user left it (like other view settings). */
export function loadTryOpen(): boolean {
  try {
    return localStorage.getItem(openKey) !== "closed";
  } catch {
    return true;
  }
}

export function saveTryOpen(open: boolean) {
  try {
    localStorage.setItem(openKey, open ? "open" : "closed");
  } catch {
    // storage not available
  }
}

/** The value at a path as keyPath writes it (results.fetch.output.items[0]); undefined if not there. */
export function valueAt(data: Record<string, unknown>, path: string): unknown {
  const m = /^[A-Za-z_]\w*/.exec(path);
  if (!m) return undefined;
  let cur: unknown = data[m[0]];
  for (const s of path.slice(m[0].length).matchAll(stepRe)) {
    const key: string | number = s[2] !== undefined ? Number(s[2]) : (s[1] ?? s[3] ?? s[4]);
    if (cur === null || typeof cur !== "object") return undefined;
    cur = (cur as Record<string | number, unknown>)[key];
  }
  return cur;
}
