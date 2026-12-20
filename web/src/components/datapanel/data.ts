import { joinTip } from "../../join";
import type { RunView } from "../../run";
import { keyPath, plural, typeOf, type Truncation } from "../../stepdata";

/** What a join means, after "join: <mode> –" above the incoming links of a step. */
export const joinText: Record<string, string> = {
  all: "starts once no incoming link is pending and at least one was followed",
  allSucceeded: joinTip.allSucceeded,
  first: "starts on the first followed link",
  each: "runs once per followed link",
};

export const cutText = (c: Truncation) => `the first ${c.kept.toLocaleString("en-US")} of ${plural(c.length, c.kind === "list" ? "entry" : c.kind === "object" ? "key" : "byte", c.kind === "list" ? "entries" : undefined)}`;

export function preview(v: unknown): string {
  if (!v || typeof v !== "object") return JSON.stringify(v) ?? "";
  const [k, x] = Object.entries(v)[0] ?? [];
  return k === undefined ? "{ }" : `{ ${k}: ${typeof x === "object" && x !== null ? "…" : JSON.stringify(x)}, … }`;
}

export interface TableData {
  rel: string;
  list: Record<string, unknown>[];
  columns: [string, string][];
}

const isObjects = (v: unknown): v is Record<string, unknown>[] => Array.isArray(v) && v.length > 0 && v.every((x) => typeOf(x) === "object");

/**
 * The output if it is a list of objects, else its first part that is one (e.g. items); rel is the path of the
 * list below the output, empty for the output itself.
 */
export function findTable(v: unknown): TableData | null {
  let found: [string, Record<string, unknown>[]] | undefined;
  if (isObjects(v)) found = ["", v];
  else if (typeOf(v) === "object") {
    const part = Object.entries(v as object).find((e): e is [string, Record<string, unknown>[]] => isObjects(e[1]));
    if (part) found = [keyPath("", part[0]), part[1]];
  }
  if (!found) return null;
  const [rel, list] = found;
  const columns = new Map<string, string>();
  for (const o of list) for (const [k, x] of Object.entries(o)) if (!columns.get(k) || columns.get(k) === "null") columns.set(k, typeOf(x));
  return { rel, list, columns: [...columns] };
}

/** "8–12", "3, 5–6". */
export function ranges(ns: number[]): string {
  const out: string[] = [];
  for (let i = 0; i < ns.length; i++) {
    let j = i;
    while (j + 1 < ns.length && ns[j + 1] === ns[j] + 1) j++;
    out.push(j > i ? `${ns[i]}–${ns[j]}` : String(ns[i]));
    i = j;
  }
  return out.join(", ");
}

/** The log lines of a step; with an entry of forEach only those of the entry ("[3/10] …") and those of no entry. */
export function stepLines(log: RunView["log"], actionId: string, entry?: number): RunView["log"] {
  return log.filter((l) => {
    if (l.actionId !== actionId) return false;
    const m = l.message.match(/^\[(\d+)\/\d+\]/);
    return !entry || !m || Number(m[1]) === entry;
  });
}

/** The entries of forEach that did not run (skipped or cancelled). */
export const notRunEntries = (entries: { index: number; status: string }[]) => entries.filter((e) => e.status === "skipped" || e.status === "cancelled").map((e) => e.index);

/** "8 succeeded · 1 failed · 2 not run" for the entries of forEach. */
export function entriesSummary(entries: { index: number; status: string }[]): string {
  const count = (s: string) => entries.filter((e) => e.status === s).length;
  const notRun = notRunEntries(entries).length;
  return [`${count("succeeded")} succeeded`, count("failed") > 0 && `${count("failed")} failed`, notRun > 0 && `${notRun} not run`].filter(Boolean).join(" · ");
}
