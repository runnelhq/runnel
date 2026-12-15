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
  /** When the test ran (in the editor). */
  ranAt: number;
}

/** Runs a test file as saved; the result is kept for this session. */
export async function runTest(path: string): Promise<TestResult> {
  running.add(path);
  notify();
  try {
    const res = await fetch(`${apiBase}/tests/run`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ path }),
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
