import { useSyncExternalStore } from "react";
import { apiBase } from "./api";
import { APIError } from "./files";
import type { Problem } from "./workflow";

// Tests in the editor (E46b, mockup E46a): running a test file (POST /tests/run) and the
// results of the tests run in this session, for the view "Result" and the explorer.

/** A difference as runnel test --json gives it. */
export interface TestDiff {
  transform?: string;
  row?: number;
  step?: string;
  kind: string;
  field?: string;
  expected: unknown;
  got: unknown;
}

/** An expected record and the one it was compared with. */
export interface TestRow {
  mark: "same" | "diff" | "missing" | "extra";
  expected?: Record<string, unknown>;
  got?: Record<string, unknown>;
  /** The fields that differ. */
  fields?: string[];
}

/** The rows of a transform under expect of a pipeline test. */
export interface TestRecords {
  transform: string;
  order: string;
  fields: string[];
  expected: number;
  got: number;
  rows: TestRow[];
  more?: number;
}

export interface TestLogLine {
  time: string;
  level: string;
  step?: string;
  msg: string;
}

export type TestStatus = "passed" | "failed" | "error";

/** What the test file gives and replaces (setup of POST /tests/run). */
export interface TestSetup {
  /** Test data by transform: records counted, a file, or a path the source reads itself. */
  inputs?: { id: string; records?: number; file?: string; path?: string }[];
  /** Outputs of the pipeline that write nothing in the test. */
  notRun?: { id: string; type: string }[];
  mocks?: string[];
  allowExternal?: string[];
  /** The expected result of a workflow. */
  expect?: { status?: string; outputs?: Record<string, unknown>; ran?: string[]; skipped?: string[] };
}

/** The result of a test (POST /tests/run). */
export interface TestResult {
  file: string;
  name: string;
  description?: string;
  target?: { kind: "workflow" | "pipeline"; name: string; path?: string };
  setup?: TestSetup;
  status: TestStatus;
  durationMs: number;
  error?: string;
  problems?: Problem[];
  diffCount: number;
  diffs: TestDiff[];
  records?: TestRecords[];
  runStatus?: string;
  outputs?: Record<string, unknown>;
  steps?: Record<string, string>;
  log: TestLogLine[];
  logTruncated?: boolean;
  /** The files "Accept actual" would write (only when asked for, for a failed test). */
  changes?: TestChange[];
  /** Why nothing or not everything can be accepted (e.g. a different status). */
  notAccepted?: string;
  /** When the test ran (in the editor). */
  ranAt: number;
}

/** A file "Accept actual" writes: its new content and the expectations it holds. */
export interface TestChange {
  path: string;
  content: string;
  transforms?: string[];
  outputs?: string[];
}

/**
 * Runs a test file as saved; the result is kept for this session. With accept, a failed
 * result also names the files "Accept actual" would write (nothing is written).
 */
export async function runTest(path: string, accept = false): Promise<TestResult> {
  running.add(path);
  notify();
  try {
    const res = await fetch(`${apiBase}/tests/run`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(accept ? { path, accept } : { path }),
    });
    const body = (await res.json()) as TestResult & { error?: string };
    if (!res.ok) throw new APIError(body.error ?? `${res.status} ${res.statusText}`, res.status);
    const result = { ...body, ranAt: Date.now() };
    results.set(path, result);
    return result;
  } finally {
    running.delete(path);
    notify();
  }
}

/**
 * Runs the tests one after the other (the server runs at most two at a time); a test that
 * cannot be started counts as not run. Returns how many passed, failed or did not run.
 */
export async function runTests(paths: string[]): Promise<Record<TestStatus, number>> {
  const count: Record<TestStatus, number> = { passed: 0, failed: 0, error: 0 };
  for (const p of paths) {
    try {
      count[(await runTest(p)).status]++;
    } catch {
      count.error++;
    }
  }
  return count;
}

// The results of this session by path, and the tests running now.
const results = new Map<string, TestResult>();
const running = new Set<string>();
const listeners = new Set<() => void>();
let version = 0;
const notify = () => {
  version++;
  for (const l of listeners) l();
};
const subscribe = (l: () => void) => {
  listeners.add(l);
  return () => listeners.delete(l);
};

/** The last result of a test in this session and whether it runs now. */
export function useTestResult(path: string): { result: TestResult | null; running: boolean } {
  useSyncExternalStore(subscribe, () => version);
  return { result: results.get(path) ?? null, running: running.has(path) };
}

/** The last results of the given tests in this session (without the ones not run yet). */
export function useTestResults(paths: string[]): { results: Map<string, TestResult>; running: Set<string> } {
  useSyncExternalStore(subscribe, () => version);
  const out = new Map<string, TestResult>();
  for (const p of paths) {
    const r = results.get(p);
    if (r) out.set(p, r);
  }
  return { results: out, running: new Set(paths.filter((p) => running.has(p))) };
}

/** How many tests of a pipeline or workflow failed or could not run in this session. */
export function useFailedTests(kind: string, name: string): number {
  useSyncExternalStore(subscribe, () => version);
  let n = 0;
  for (const r of results.values()) if (r.status !== "passed" && r.target?.kind === kind && r.target.name === name) n++;
  return n;
}

/** The symbol of a result, never shown without it (ADR 0011). */
export const statusLook: Record<TestStatus, { symbol: string; label: string; tone: "success" | "danger" | "warning" }> = {
  passed: { symbol: "✔", label: "Passed", tone: "success" },
  failed: { symbol: "✖", label: "Failed", tone: "danger" },
  error: { symbol: "!", label: "Error", tone: "warning" },
};

/** A value of a record or an output as text: strings as they are, the rest as JSON. */
export function valueText(v: unknown): string {
  if (v === undefined) return "";
  if (typeof v === "string") return v;
  return JSON.stringify(v);
}

/** The type of the first value of a field that is not null, as in "fields:" (int, decimal …). */
export function fieldType(rows: TestRow[], field: string): string {
  for (const r of rows) {
    const v = r.got?.[field] ?? r.expected?.[field];
    if (v === null || v === undefined) continue;
    if (typeof v === "number") return Number.isInteger(v) ? "int" : "decimal";
    if (typeof v === "boolean") return "bool";
    if (typeof v === "string") return "string";
    return "json";
  }
  return "";
}

const diffValue = (v: unknown) => {
  const s = JSON.stringify(v) ?? "null";
  return s.length > 80 ? s.slice(0, 80) + "…" : s;
};

/** A difference in a line, as runnel test prints it. */
export function diffText(d: TestDiff): string {
  const at = `${d.transform} row ${d.row}`;
  switch (d.kind) {
    case "status":
      return `status: expected ${d.expected}, got ${d.got}`;
    case "output":
      return d.got === undefined || d.got === null
        ? `output ${d.field}: missing (expected ${diffValue(d.expected)})`
        : `output ${d.field}: expected ${diffValue(d.expected)}, got ${diffValue(d.got)}`;
    case "not ran":
      return `step ${d.step} did not run (${d.got})`;
    case "not skipped":
      return `step ${d.step} was not skipped (${d.got})`;
    case "value":
      return `${at} field ${d.field}: expected ${diffValue(d.expected)}, got ${diffValue(d.got)}`;
    case "missing field":
      return `${at}: missing field ${d.field} (expected ${diffValue(d.expected)})`;
    case "extra field":
      return `${at}: extra field ${d.field} (got ${diffValue(d.got)})`;
    case "missing record":
      return `${at}: missing record ${diffValue(d.expected)}`;
    default:
      return `${at}: extra record ${diffValue(d.got)}`;
  }
}

/** What a test runs, read from its text: "pipeline: orders" or "workflow: daily-report". */
export function testTarget(text: string): { kind: "pipeline" | "workflow"; name: string } | null {
  const m = /^(pipeline|workflow):[ \t]*["']?([^\s"'#]+)/m.exec(text);
  return m ? { kind: m[1] as "pipeline" | "workflow", name: m[2] } : null;
}

/** A new test file for a pipeline or workflow: a small valid start with hints (decision for E46b3). */
export function testTemplate(kind: "pipeline" | "workflow", name: string): string {
  const head = `kind: Test\napiVersion: runnel/v1\n${kind}: ${name}\n`;
  return kind === "workflow"
    ? head +
        "# Steps that do not really run, with the output they give, e.g.\n#   fetch: { output: { status: 200 } }\nmocks: {}\n" +
        "expect:\n  status: success\n"
    : head +
        "# Test data instead of what a transform reads, e.g.\n#   read: { records: [ { nr: 1 } ] }\ninputs: {}\n" +
        "# The records expected at a transform, e.g.\n#   write: { records: [] }\nexpect: {}\n";
}
