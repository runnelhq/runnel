import { apiBase } from "./api";
import { APIError } from "./files";
import type { Problem } from "./workflow";

/**
 * Saving a selection of a workflow as a building block (E45, mockup design/mockups/e45-extract.html):
 * POST /extract shows both files (preview) or writes them (save).
 */

/** Where a value is used: a step and the field of its configuration, or "links" and "outputs" of the workflow. */
export interface Use {
  step: string;
  field?: string;
}

/** A field under with: (a value from outside) or an output (a value used later). */
export interface ExtractValue {
  /** The reference as written, e.g. params.DAY; the key for renaming it. */
  key: string;
  name: string;
  type?: string;
  secret?: boolean;
  /** What the new step passes (fields) or the value inside (outputs). */
  value: string;
  usedBy: Use[];
}

/** A link of the new step and the links it replaces. */
export interface ExtractLink {
  from: string;
  to: string;
  when?: string;
  was: string[];
}

export interface Extracted {
  action: string;
  workflow: string;
  fields: ExtractValue[];
  outputs: ExtractValue[];
  links: ExtractLink[];
  references: number;
  file: string;
  errors: number;
  warnings: number;
  problems: Problem[];
  saved: boolean;
  etag?: string;
}

/** A reason why the selection cannot be moved; select names the actions that would resolve it. */
export interface Reason {
  text: string;
  hint?: string;
  select?: string[];
}

/** The selection cannot be moved cleanly (422 with reasons). */
export class Refused extends Error {
  readonly reasons: Reason[];
  constructor(reasons: Reason[]) {
    super(reasons.map((r) => r.text).join("; "));
    this.reasons = reasons;
  }
}

export interface ValueChoice {
  name?: string;
  type?: string;
}

export interface ExtractRequest {
  path: string;
  content: string;
  file: string;
  ids: string[];
  label: string;
  step?: string;
  fields?: Record<string, ValueChoice>;
  outputs?: Record<string, ValueChoice>;
  save?: boolean;
  etag?: string;
}

/** Types of fields under with: and of outputs (model.FieldTypes, model.OutputTypes). */
export const fieldTypes = ["string", "integer", "number", "boolean"];
export const outputTypes = [...fieldTypes, "datetime", "list", "object", "any"];

/** Asks the server for the preview or, with save, writes both files. */
export async function extract(req: ExtractRequest): Promise<Extracted> {
  const res = await fetch(`${apiBase}/extract`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(req),
  });
  const body = (await res.json().catch(() => ({}))) as Partial<Extracted> & { error?: string; reasons?: Reason[] };
  if (res.status === 422 && body.reasons) throw new Refused(body.reasons);
  if (!res.ok) {
    const first = body.problems?.find((p) => p.severity === "error");
    throw new APIError(first ? `${body.error}: ${first.message}` : (body.error ?? `${res.status} ${res.statusText}`), res.status);
  }
  return body as Extracted;
}

/** Proposes the name of a building block for a selection: lowercase letters, digits and -, not an id of the workflow. */
export function proposeName(ids: string[], taken: string[]): string {
  const clean = (s: string) =>
    s
      .toLowerCase()
      .replace(/[^a-z0-9-]+/g, "-")
      .replace(/^[^a-z]+|-+$/g, "");
  const base = clean(ids.length > 1 ? `${ids[0]}-${ids[ids.length - 1]}` : `${ids[0] ?? ""}-block`) || "block";
  let name = base;
  for (let n = 2; taken.includes(name); n++) name = `${base}-${n}`;
  return name;
}

/** "unpack-orders" → "Unpack orders". */
export const labelOf = (name: string) => (name.charAt(0).toUpperCase() + name.slice(1)).replace(/-/g, " ");

/** A line of the changes of a file: unchanged, added, removed, or a gap of unchanged lines left out. */
export interface DiffLine {
  kind: "same" | "add" | "del" | "gap";
  text: string;
}

/**
 * The changes from a to b by lines (longest common subsequence), with up to context unchanged lines around
 * each change; longer runs of unchanged lines become one gap. Very large texts are compared only after their
 * common start and end.
 */
export function lineDiff(a: string, b: string, context = 2): DiffLine[] {
  const x = a.replace(/\r\n/g, "\n").split("\n");
  const y = b.replace(/\r\n/g, "\n").split("\n");
  let start = 0;
  while (start < x.length && start < y.length && x[start] === y[start]) start++;
  let end = 0;
  while (end < x.length - start && end < y.length - start && x[x.length - 1 - end] === y[y.length - 1 - end]) end++;
  const xs = x.slice(start, x.length - end);
  const ys = y.slice(start, y.length - end);
  const lines: DiffLine[] = x.slice(0, start).map((text) => ({ kind: "same", text }));
  if (xs.length * ys.length > 4_000_000) {
    lines.push(...xs.map((text) => ({ kind: "del" as const, text })), ...ys.map((text) => ({ kind: "add" as const, text })));
  } else {
    // lcs[i][j]: length of the common subsequence of xs[i:] and ys[j:].
    const lcs = Array.from({ length: xs.length + 1 }, () => new Uint32Array(ys.length + 1));
    for (let i = xs.length - 1; i >= 0; i--)
      for (let j = ys.length - 1; j >= 0; j--) lcs[i][j] = xs[i] === ys[j] ? lcs[i + 1][j + 1] + 1 : Math.max(lcs[i + 1][j], lcs[i][j + 1]);
    let i = 0;
    let j = 0;
    while (i < xs.length || j < ys.length) {
      if (i < xs.length && j < ys.length && xs[i] === ys[j]) {
        lines.push({ kind: "same", text: xs[i++] });
        j++;
      } else if (i < xs.length && (j === ys.length || lcs[i + 1][j] >= lcs[i][j + 1])) {
        lines.push({ kind: "del", text: xs[i++] });
      } else {
        lines.push({ kind: "add", text: ys[j++] });
      }
    }
  }
  lines.push(...x.slice(x.length - end).map((text) => ({ kind: "same" as const, text })));
  return collapse(lines, context);
}

function collapse(lines: DiffLine[], context: number): DiffLine[] {
  const near = lines.map(() => false);
  lines.forEach((l, i) => {
    if (l.kind === "same") return;
    for (let k = Math.max(0, i - context); k <= Math.min(lines.length - 1, i + context); k++) near[k] = true;
  });
  const out: DiffLine[] = [];
  for (let i = 0; i < lines.length; ) {
    if (near[i]) {
      out.push(lines[i++]);
      continue;
    }
    let n = 0;
    for (; i < lines.length && !near[i]; i++) n++;
    out.push({ kind: "gap", text: `${n} unchanged ${n === 1 ? "line" : "lines"}` });
  }
  return out;
}
