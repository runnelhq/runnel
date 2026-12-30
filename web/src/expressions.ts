import { shared, useLoad, type Source } from "./load";
import { request } from "./request";
import type { Action, CompositeAction, Parameter, Workflow } from "./workflow";
import { compositeRoots } from "./rules";

/**
 * Expressions in the editor (roadmap S35, mockup design/mockups/s35-expressions.html):
 * the reference of names and functions from the server, tokens for highlighting,
 * suggestions at the cursor, and where a reported problem lies in a value.
 */

/** A name of the context or a function (internal/expr/docs.go). */
export interface ExprDoc {
  name: string;
  signature?: string;
  type: string;
  description: string;
  example?: string;
  group?: string;
  fields?: ExprDoc[];
}

export interface VariableDoc {
  name: string;
  value: string;
  source: string;
}

/** GET /expressions. */
export interface ExprReference {
  roots: ExprDoc[];
  functions: ExprDoc[];
  variables: VariableDoc[];
}

const empty: ExprReference = { roots: [], functions: [], variables: [] };
// The variables offered in ${…} come from project.yaml and the environments.
const sources: Source[] = ["server", "tree", "project"];
const load = shared(() => request<ExprReference>("/expressions"), ...sources);

/** useReference returns the reference of names and functions (empty until loaded). */
export const useReference = (): ExprReference => useLoad("", load, { on: sources }).data ?? empty;

/** What an expression field knows besides the reference: the workflow it belongs to. */
export interface ExprContext {
  ref: ExprReference;
  params: Parameter[];
  /** Ids of the actions of the workflow (for results.<id>). */
  actions: string[];
  /**
   * Transforms with incoming records: the known fields of the record (record.<name>),
   * empty while they are unknown. Missing where there is no record.
   */
  record?: { name: string; type?: string }[];
  /** The ids of the transforms the incoming records come from (for the description of record.<name>). */
  recordFrom?: string[];
  /** A composite action (ADR 0034): its fields under with: (with.<name>); missing elsewhere. */
  with?: { name: string; type?: string; description?: string }[];
  /** In a value of core.set: the values above it (values.<name>, S133a); missing elsewhere. */
  values?: NamedValue[];
  /** The values of the actions of type core.set without forEach, by id (results.<id>.output.<name>). */
  sets?: Record<string, NamedValue[]>;
  /** The values of the actions of type core.get-state with values (S166), without forEach, by id. */
  states?: Record<string, NamedValue[]>;
  /** In the field for a key of the state: the keys of the project with their use (S165); missing elsewhere. */
  keys?: { name: string; warning?: string; text: string }[];
}

/** A named value of core.set (S133a). */
export interface NamedValue {
  name: string;
  type?: string;
  description?: string;
}

/** The action that names values (S133a). */
export const setType = "core.set";

/** The action that reads values an earlier run has kept; with values it reads several, each by a name (S166). */
const getStateType = "core.get-state";

/** The values an action of type core.set or core.get-state names, in their order; entries without a name are left out. */
export function setValues(a: Action): NamedValue[] {
  const list = a.with?.values;
  if (!Array.isArray(list)) return [];
  return list.flatMap((v) => {
    if (!v || typeof v !== "object") return [];
    const e = v as Record<string, unknown>;
    const name = typeof e.name === "string" ? e.name : "";
    if (!name) return [];
    return [{ name, type: typeof e.type === "string" && e.type ? e.type : "string", description: typeof e.description === "string" ? e.description : undefined }];
  });
}

/** The values of the actions of a type by id; with forEach, output holds the entries instead (items). */
function namedOf(wf: Workflow, type: string): Record<string, NamedValue[]> {
  const out: Record<string, NamedValue[]> = {};
  for (const a of wf.actions ?? []) if (a.type === type && !a.forEach) out[a.id] = setValues(a);
  return out;
}

const namedValues = (wf: Workflow) => ({ sets: namedOf(wf, setType), states: namedOf(wf, getStateType) });

/** What a core.get-state with values gives for each of them; the type of a value is its own. */
const stateParts: Record<string, { type?: string; info: string }> = {
  values: { info: "The value, else its default" },
  found: { type: "bool", info: "Whether there is a value" },
  updated: { type: "datetime", info: "When the value was set; null if there is none" },
};

/** The names after results.<id>.output. or results.<id>.output.<part>. (path) of a core.get-state with values. */
function stateOptions(path: string[], ctx: ExprContext): Suggestion[] | null {
  const values = ctx.states?.[path[1]];
  if (path[0] !== "results" || path[2] !== "output" || !values?.length) return null;
  if (path.length === 3) return Object.entries(stateParts).map(([name, p]) => ({ label: name, apply: name, detail: "map", info: `${p.info}, by name`, kind: "field" }));
  const part = path.length === 4 && Object.hasOwn(stateParts, path[3]) ? stateParts[path[3]] : null;
  return part && values.map((v) => ({ label: v.name, apply: v.name, detail: part.type ?? v.type ?? "string", info: part.info, kind: "field" }));
}

/** The root values in a value of core.set; the reference of the workflow leaves it out (S133a). */
const valuesRoot: ExprDoc = { name: "values", type: "map", description: "The values above this one in the list, by name, e.g. values.from" };

/** The context of the value of an entry of core.set: values holds the given values above it. */
export function withValues(ctx: ExprContext, values: NamedValue[]): ExprContext {
  const roots = ctx.ref.roots.some((r) => r.name === "values") ? ctx.ref.roots : [valuesRoot, ...ctx.ref.roots];
  return { ...ctx, ref: { ...ctx.ref, roots }, values };
}

/** The root record of a transform; the reference of the server only has those of workflows. */
const recordRoot: ExprDoc = { name: "record", type: "map", description: "The incoming record: its fields by name, e.g. record.amount" };

/** The context of a field of a transform that receives records with the given (known) fields from the given transforms. */
export function withRecord(ctx: ExprContext, fields: { name: string; type?: string }[], from: string[] = []): ExprContext {
  return { ...ctx, ref: { ...ctx.ref, roots: [recordRoot, ...ctx.ref.roots] }, record: fields, recordFrom: from };
}

/** Names highlighted besides those of every expression: record only where there is an incoming record (E33). */
export function extraRoots(ctx: ExprContext): string[] {
  return ctx.record ? ["record"] : [];
}

/** How a field of the record is written: record.name, or record["unit price"] for a name that is no identifier. */
export function recordAccess(name: string): string {
  return /^[A-Za-z_]\w*$/.test(name) ? `record.${name}` : `record[${JSON.stringify(name)}]`;
}

/** The root with of a composite action; the reference of the server only has those of workflows. */
const withRoot: ExprDoc = { name: "with", type: "map", description: "The fields of the call of the composite action, by name, e.g. with.source" };

export function exprContext(ref: ExprReference, wf: Workflow, head?: CompositeAction): ExprContext {
  if (head) {
    const roots = [withRoot, ...ref.roots.filter((r) => compositeRoots.has(r.name))];
    const fields = (head.fieldNames ?? []).map((name) => ({ name, type: head.with?.[name]?.type ?? "string", description: head.with?.[name]?.description }));
    return { ref: { ...ref, roots, variables: [] }, params: [], actions: (wf.actions ?? []).map((a) => a.id), with: fields, ...namedValues(wf) };
  }
  // A pipeline has no results of actions; record follows with the fields of the links (S25a2).
  if (wf.kind === "pipeline") {
    return { ref: { ...ref, roots: ref.roots.filter((r) => !["result", "results", "action", "connection", "values"].includes(r.name)) }, params: wf.parameters ?? [], actions: [] };
  }
  // values only exists in the values of core.set (S133a); withValues adds it there.
  return {
    ref: { ...ref, roots: ref.roots.filter((r) => r.name !== "transform" && r.name !== "values") },
    params: wf.parameters ?? [],
    actions: (wf.actions ?? []).map((a) => a.id),
    ...namedValues(wf),
  };
}

// --- Tokens ---------------------------------------------------------------------

export type TokenKind = "var" | "brace" | "expr" | "root" | "fn" | "string" | "number";

export interface Token {
  from: number;
  to: number;
  kind: TokenKind;
}

const rootNames = ["params", "vars", "env", "run", "result", "results", "values"];

/**
 * tokens finds ${…} variables and {{ … }} expressions in a value and, inside the
 * expressions, the names of the context, function calls, texts and numbers.
 * The kind "expr" covers a whole expression (its background).
 */
export function tokens(text: string, roots: readonly string[] = []): Token[] {
  const out: Token[] = [];
  let i = 0;
  while (i < text.length) {
    const v = text.indexOf("${", i);
    const e = text.indexOf("{{", i);
    if (v < 0 && e < 0) break;
    if (v >= 0 && (e < 0 || v < e)) {
      const end = text.indexOf("}", v + 2);
      const to = end < 0 ? text.length : end + 1;
      out.push({ from: v, to, kind: "var" });
      i = to;
      continue;
    }
    const close = text.indexOf("}}", e + 2);
    const to = close < 0 ? text.length : close + 2;
    out.push({ from: e, to, kind: "expr" }, { from: e, to: e + 2, kind: "brace" });
    inner(text, e + 2, close < 0 ? text.length : close, out, roots);
    if (close >= 0) out.push({ from: close, to: close + 2, kind: "brace" });
    i = to;
  }
  return out;
}

function inner(text: string, from: number, to: number, out: Token[], roots: readonly string[]) {
  const re = /'(?:[^'\\]|\\.)*'?|"(?:[^"\\]|\\.)*"?|\$\{[^}]*\}?|\b\d+(?:\.\d+)?\b|[A-Za-z_]\w*/g;
  re.lastIndex = from;
  const part = text.slice(0, to);
  let m: RegExpExecArray | null;
  while ((m = re.exec(part))) {
    const s = m[0];
    const start = m.index;
    const end = start + s.length;
    const before = text[start - 1];
    if (s[0] === "'" || s[0] === '"') out.push({ from: start, to: end, kind: "string" });
    else if (s.startsWith("${")) out.push({ from: start, to: end, kind: "var" });
    else if (/^\d/.test(s)) out.push({ from: start, to: end, kind: "number" });
    else if (before !== "." && text.slice(end).match(/^\s*\(/)) out.push({ from: start, to: end, kind: "fn" });
    else if (before !== "." && (rootNames.includes(s) || roots.includes(s))) out.push({ from: start, to: end, kind: "root" });
  }
}

// --- Suggestions ----------------------------------------------------------------

export interface Suggestion {
  label: string;
  /** Text inserted instead of the word before the cursor. */
  apply: string;
  /** Short type shown on the right, e.g. "integer". */
  detail?: string;
  info?: string;
  /** P parameter, V variable, R field of a result or the run, ƒ function, C context. */
  kind: "param" | "variable" | "field" | "function" | "root" | "pattern" | "key";
  /** What is odd about it, before the detail. */
  warning?: string;
  /** Characters before the word that apply replaces too, e.g. the dot of record. for record["unit price"]. */
  back?: number;
}

export interface Suggestions {
  /** Start of the word before the cursor that the suggestions replace. */
  from: number;
  options: Suggestion[];
}

/** Common patterns of formatDate and parseDate, with an example. */
const datePatterns: [string, string][] = [
  ["dd.MM.yyyy", "19.11.2026"],
  ["yyyy-MM-dd", "2026-11-19"],
  ["yyyyMMdd", "20261119"],
  ["dd.MM.yyyy HH:mm", "19.11.2026 14:30"],
];

/** Where the cursor is: in a variable ${…}, in an expression {{ … }} or in plain text. */
export function place(text: string, pos: number): { in: "var" | "expr" | "text"; start: number } {
  const before = text.slice(0, pos);
  const e = before.lastIndexOf("{{");
  const v = before.lastIndexOf("${");
  if (e >= 0 && e > v && before.indexOf("}}", e) < 0) return { in: "expr", start: e + 2 };
  // After ":-" the default of ${NAME:-text} is plain text (K1).
  if (v >= 0 && before.indexOf("}", v) < 0 && !before.slice(v).includes(":-")) return { in: "var", start: v + 2 };
  return { in: "text", start: pos };
}

/** The innermost function call around the cursor and the open text the cursor is in, if any. */
export function scan(text: string, pos: number): { call: { name: string; arg: number } | null; quote: { char: string; start: number } | null } {
  const p = place(text, pos);
  if (p.in !== "expr") return { call: null, quote: null };
  const s = text.slice(p.start, pos);
  const stack: { name: string | null; arg: number }[] = [];
  let quote: { char: string; start: number } | null = null;
  for (let i = 0; i < s.length; i++) {
    const c = s[i];
    if (quote) {
      if (c === "\\") i++;
      else if (c === quote.char) quote = null;
      continue;
    }
    if (c === "'" || c === '"') quote = { char: c, start: p.start + i };
    else if (c === "(") stack.push({ name: s.slice(0, i).match(/([A-Za-z_]\w*)\s*$/)?.[1] ?? null, arg: 0 });
    else if (c === "[") stack.push({ name: null, arg: 0 });
    else if (c === ")" || c === "]") stack.pop();
    else if (c === "," && stack.length > 0) stack[stack.length - 1].arg++;
  }
  const top = stack[stack.length - 1];
  return { call: top?.name ? { name: top.name, arg: top.arg } : null, quote };
}

function paramInfo(p: Parameter) {
  const parts = ["Parameter of this workflow"];
  if (p.default !== undefined && p.default !== "") parts.push(`default ${p.default}`);
  if (p.required) parts.push("required");
  return parts.join(" · ") + (p.description ? `\n${p.description}` : "");
}

/**
 * suggest returns the suggestions for the cursor position, or null where there are
 * none (plain text). explicit is set when they were asked for (Ctrl+Space).
 */
export function suggest(text: string, pos: number, ctx: ExprContext, explicit = false): Suggestions | null {
  const p = place(text, pos);
  if (p.in === "text") {
    if (!ctx.keys || text.includes("{")) return null;
    return { from: 0, options: ctx.keys.map((k) => ({ label: k.name, apply: k.name, detail: k.warning && k.text ? `· ${k.text}` : k.text, warning: k.warning, kind: "key" })) };
  }
  const before = text.slice(p.start, pos);

  if (p.in === "var") {
    const word = before.match(/[\w:]*$/)![0];
    const close = text[pos] === "}" ? "" : "}";
    const seen = new Set<string>();
    const options: Suggestion[] = [];
    for (const prm of ctx.params) {
      seen.add(prm.name);
      options.push({ label: prm.name, apply: prm.name + close, detail: prm.type ?? "string", info: paramInfo(prm), kind: "param" });
    }
    for (const v of ctx.ref.variables) {
      if (seen.has(v.name)) continue;
      options.push({ label: v.name, apply: v.name + close, detail: v.value, info: `Variable · ${v.source}`, kind: "variable" });
    }
    return { from: pos - word.length, options };
  }

  // In a text of formatDate/parseDate's pattern argument: common patterns.
  const { call, quote } = scan(text, pos);
  if (quote) {
    if (call && (call.name === "formatDate" || call.name === "parseDate") && call.arg === 1) {
      const q = quote.char;
      const from = quote.start;
      const closing = text[pos] === q ? "" : q;
      return {
        from,
        options: datePatterns.map(([pat, ex]) => ({ label: `${q}${pat}${q}`, apply: `${q}${pat}${closing}`, detail: ex, kind: "pattern" })),
      };
    }
    return null;
  }

  const m = before.match(/(?:([A-Za-z_]\w*(?:\.[A-Za-z_]\w*)*)\.)?([A-Za-z_]\w*)?$/)!;
  const path = m[1];
  const word = m[2] ?? "";
  const from = pos - word.length;
  if (!path) {
    if (!word && !explicit && !/(^|[\s(,!&|+\-*/<>=?:[])$/.test(before)) return null;
    const options: Suggestion[] = ctx.ref.roots.map((r) => ({ label: r.name, apply: r.name, detail: r.type, info: r.description, kind: "root" as const }));
    for (const f of ctx.ref.functions) {
      options.push({ label: f.name, apply: f.name + "(", detail: f.type, info: `${f.signature}\n${f.description}`, kind: "function" });
    }
    return { from, options };
  }
  const parts = path.split(".");
  const root = ctx.ref.roots.find((r) => r.name === parts[0]);
  if (!root) return null;
  if (parts.length === 1) return afterRoot(root, ctx, from);
  if (parts.length === 2 && root.name === "results") return { from, options: fieldsOf(root.fields) };
  // The values of core.set (S133a): results.<id>.output.<name>.
  const set = root.name === "results" && parts.length === 3 && parts[2] === "output" ? ctx.sets?.[parts[1]] : undefined;
  if (set) return { from, options: set.map((v) => ({ label: v.name, apply: v.name, detail: v.type ?? "string", info: v.description ?? `Value of ${parts[1]}`, kind: "field" })) };
  const state = stateOptions(parts, ctx);
  return state && { from, options: state };
}

/** What pointing at a name shows: its type and description. */
export interface NameInfo {
  from: number;
  to: number;
  head: string;
  body: string;
}

/**
 * describe returns what is known about the named value at pos in an expression: values.<name>
 * in a value of core.set, results.<id>.output.<name> of a core.set (S133a) and
 * results.<id>.output.values.<name> (also found and updated) of a core.get-state (S166); null elsewhere.
 */
export function describe(text: string, pos: number, ctx: ExprContext): NameInfo | null {
  const field = ctx.record && describeRecord(text, pos, ctx);
  if (field) return field;
  const re = /(?<![\w.])(?:values\.([A-Za-z_]\w*)|results\.([A-Za-z_]\w*)\.output\.([A-Za-z_]\w*)(?:\.([A-Za-z_]\w*))?)(?!\w)/g;
  let m: RegExpExecArray | null;
  while ((m = re.exec(text))) {
    const from = m.index;
    const [all, above, id, name, inner] = m;
    const state = id !== undefined && inner !== undefined && Object.hasOwn(stateParts, name) ? ctx.states?.[id]?.find((x) => x.name === inner) : undefined;
    // What follows the value of a core.set belongs to the value itself.
    const path = state || inner === undefined ? all : all.slice(0, -inner.length - 1);
    const to = from + path.length;
    if (pos < from || pos > to) continue;
    if (place(text, from).in !== "expr") return null;
    if (state) return { from, to, head: `${path}: ${stateParts[name].type ?? state.type ?? "string"}`, body: `${stateParts[name].info} · read by ${id} (core.get-state)` };
    const v = above !== undefined ? ctx.values?.find((x) => x.name === above) : ctx.sets?.[id]?.find((x) => x.name === name);
    if (!v) return null;
    const origin = above !== undefined ? "Value set above" : `Value of ${id} (core.set)`;
    return { from, to, head: `${path}: ${v.type ?? "string"}`, body: v.description ? `${origin} · ${v.description}` : origin };
  }
  return null;
}

/** record.<name> or record["<name>"] at pos: the type of the field and where it comes from (E33). */
function describeRecord(text: string, pos: number, ctx: ExprContext): NameInfo | null {
  const re = /(?<![\w.])record(?:\.([A-Za-z_]\w*)|\[\s*("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')\s*\])/g;
  let m: RegExpExecArray | null;
  while ((m = re.exec(text))) {
    const from = m.index;
    const to = from + m[0].length;
    if (pos < from || pos > to) continue;
    if (place(text, from).in !== "expr") return null;
    const name = m[1] ?? quoted(m[2]);
    const f = name === null ? undefined : ctx.record?.find((x) => x.name === name);
    if (!f) return null;
    if (f.type === "calculated") return { from, to, head: m[0], body: "Calculated above in this list" };
    const sources = ctx.recordFrom ?? [];
    const origin = sources.length > 0 ? `Field of the incoming record · from ${sources.join(", ")}` : "Field of the incoming record";
    return { from, to, head: `${m[0]}: ${f.type ?? "any"}`, body: origin };
  }
  return null;
}

/** The text of a quoted name in record["…"] or record['…'], or null if it cannot be read. */
function quoted(q: string): string | null {
  const inside = q.slice(1, -1);
  try {
    return q[0] === '"' ? (JSON.parse(q) as string) : (JSON.parse(`"${inside.replace(/\\'/g, "'").replace(/"/g, '\\"')}"`) as string);
  } catch {
    return null;
  }
}

/** The fields of a root of the reference as suggestions. */
function fieldsOf(docs: ExprDoc[] | undefined): Suggestion[] {
  return (docs ?? []).map((f) => ({ label: f.name, apply: f.name, detail: f.type, info: f.description, kind: "field" }));
}

/** The suggestions right after a root and its dot, e.g. params. or results. */
function afterRoot(root: ExprDoc, ctx: ExprContext, from: number): Suggestions | null {
  switch (root.name) {
    case "params":
      return { from, options: ctx.params.map((prm) => ({ label: prm.name, apply: prm.name, detail: prm.type ?? "string", info: paramInfo(prm), kind: "param" })) };
    case "vars": {
      const names = new Map<string, Suggestion>();
      for (const v of ctx.ref.variables) names.set(v.name, { label: v.name, apply: v.name, detail: v.value, info: `Variable · ${v.source}`, kind: "variable" });
      for (const prm of ctx.params) names.set(prm.name, { label: prm.name, apply: prm.name, detail: "string", info: paramInfo(prm), kind: "param" });
      return { from, options: [...names.values()] };
    }
    case "results":
      return { from, options: ctx.actions.map((id) => ({ label: id, apply: id, detail: "result", info: `Result of action ${id}`, kind: "field" })) };
    case "record":
      return { from, options: (ctx.record ?? []).map(recordField) };
    case "values":
      return { from, options: (ctx.values ?? []).map((v) => ({ label: v.name, apply: v.name, detail: v.type ?? "string", info: v.description ?? "Value set above", kind: "field" as const })) };
    case "with":
      return {
        from,
        options: (ctx.with ?? []).map((f) => ({ label: f.name, apply: f.name, detail: f.type ?? "string", info: f.description ?? "Field of the call", kind: "field" as const })),
      };
    default:
      return root.fields ? { from, options: fieldsOf(root.fields) } : null;
  }
}

/** A field of the incoming record after "record."; a name that is no identifier replaces the dot: record["unit price"]. */
function recordField(f: { name: string; type?: string }): Suggestion {
  const access = recordAccess(f.name);
  const bracket = access.startsWith("record[");
  return { label: f.name, apply: access.slice(bracket ? 6 : 7), back: bracket ? 1 : 0, detail: f.type ?? "field", info: `Field of the incoming record\n${access}`, kind: "field" };
}

// --- Problems ---------------------------------------------------------------------

/** A problem reported by the server, located in the value of a field. */
export interface Located {
  from: number;
  to: number;
  message: string;
  /** A replacement for a misspelt name: replace the text at from–to with fix. */
  fix?: string;
  /** The opening bracket that a syntax error leaves unclosed (framed, not underlined). */
  bracket?: boolean;
}

function distance(a: string, b: string): number {
  const d = Array.from({ length: a.length + 1 }, (_, i) => [i, ...Array<number>(b.length).fill(0)]);
  for (let j = 1; j <= b.length; j++) d[0][j] = j;
  for (let i = 1; i <= a.length; i++)
    for (let j = 1; j <= b.length; j++)
      d[i][j] = Math.min(d[i - 1][j] + 1, d[i][j - 1] + 1, d[i - 1][j - 1] + (a[i - 1] === b[j - 1] ? 0 : 1));
  return d[a.length][b.length];
}

/** The closest of the names, if it is close enough to be a typing error. */
function closest(name: string, names: string[]): string | undefined {
  let best: string | undefined;
  let bestD = Math.max(1, Math.min(2, Math.floor(name.length / 3)));
  for (const n of names) {
    const dist = distance(name.toLowerCase(), n.toLowerCase());
    if (dist <= bestD && n !== name) {
      best = n;
      bestD = dist - 1;
    }
  }
  return best;
}

/**
 * locate finds a problem of an expression in a value: the server reports
 * `expression {{ CODE }}: MESSAGE`; an unknown name is marked itself, other problems
 * mark the whole expression. Messages without an expression are not located.
 */
export function locate(text: string, message: string, ctx: ExprContext): Located | null {
  const m = message.match(/expression \{\{ (.*?) \}\}: (.*)$/s);
  if (!m) return null;
  const [, code, msg] = m;
  let start = -1;
  for (const t of tokens(text)) {
    if (t.kind === "expr" && text.slice(t.from + 2, t.to - 2).trim() === code.trim()) {
      start = t.from;
      break;
    }
  }
  if (start < 0) {
    const i = text.indexOf(code);
    if (i < 0) return null;
    start = i;
  }
  const end = text.indexOf("}}", start);
  const exprEnd = end < 0 ? text.length : end + 2;
  const unknown = msg.match(/unknown name (\w+)/);
  if (unknown) {
    const re = new RegExp(`(^|[^.\\w])(${unknown[1]})\\b`);
    const at = re.exec(text.slice(start, exprEnd));
    if (at) {
      const from = start + at.index + at[1].length;
      const names = [...rootNames, ...ctx.ref.functions.map((f) => f.name)];
      const fix = closest(unknown[1], names);
      return { from, to: from + unknown[1].length, message: fix ? `${msg} – did you mean ${fix}?` : msg, fix };
    }
  }
  return { from: start, to: exprEnd, message: msg };
}
