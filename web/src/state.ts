import { createContext } from "react";
import { shared, useLoad, type Source } from "./load";
import { request } from "./request";

/**
 * The state of the project between runs (ADR 0036, mockups S104c2 and S165): GET /state for the values and the use
 * of the keys, GET, PUT and DELETE /state/{key} for a value.
 */
export interface StateValue {
  /** Empty for runs without an environment. */
  environment: string;
  key: string;
  type: string;
  /** The value as text, also numbers, which could lose digits in JavaScript. */
  text: string;
  /** The text is only the beginning (in the list). */
  truncated?: boolean;
  updated: string;
  /** Another one after every change; saving and deleting name the one they mean. */
  rev: number;
  /** The run that stored the value; missing if it was changed by hand. */
  runId?: string;
  path?: string;
}

/** A step that uses a key. */
export interface StateKeyUse {
  path: string;
  step: string;
  set?: boolean;
  /** The key of the step has a variable or an expression; this one fits. */
  computed?: boolean;
}

/** A key that has a value or that a step names. */
export interface StateKey {
  key: string;
  /** The type a Get State step names, if any. */
  type?: string;
  uses: StateKeyUse[];
  /** set-twice: several files replace each other's value; never-set: read, but nothing sets it. */
  hint?: "set-twice" | "never-set";
  /** never-set: a similar key that a step sets. */
  suggestion?: string;
}

export interface StateList {
  values: StateValue[];
  keys: StateKey[];
  /** A step of the project reads or sets the state. */
  used: boolean;
}

/** A key in the state view: with the environment of its value, or null without any value. */
export interface StateTarget {
  environment: string | null;
  key: string;
}

export const stateId = (v: StateTarget) => (v.environment === null ? `:${v.key}` : `${v.environment}/${v.key}`);

const target = (v: { environment: string; key: string }, query: Record<string, string> = {}) =>
  `/state/${encodeURIComponent(v.key)}?${new URLSearchParams({ environment: v.environment, ...query })}`;

export const fetchState = () => request<StateList>("/state");
export const fetchStateValue = (v: { environment: string; key: string }) => request<StateValue>(target(v));
export const saveStateValue = (v: StateValue, text: string) =>
  request<StateValue>(target(v), { method: "PUT", json: { text, rev: v.rev } });
export const deleteStateValue = (v: StateValue) => request<void>(target(v, { rev: String(v.rev) }), { method: "DELETE" });

/**
 * The rows of the state view: the values of an environment (null: all), then the keys without a value anywhere, which
 * belong to no environment; those whose key contains the text, upper and lower case alike, and with hints only those
 * that have one.
 */
export function stateRows(list: StateList, filter: { environment: string | null; text: string; hints: boolean }) {
  const q = filter.text.trim().toLowerCase();
  const byKey = new Map(list.keys.map((k) => [k.key, k]));
  const fits = (key: string) => key.toLowerCase().includes(q) && (!filter.hints || !!byKey.get(key)?.hint);
  const stored = new Set(list.values.map((v) => v.key));
  return {
    values: list.values.filter((v) => (filter.environment === null || v.environment === filter.environment) && fits(v.key)),
    open: list.keys.filter((k) => !stored.has(k.key) && fits(k.key)),
  };
}

/** The files that set a key (with a fixed name) or read it, each once. */
export function filesOfKey(k: StateKey | undefined) {
  const files = (set: boolean) => [...new Set((k?.uses ?? []).filter((u) => !!u.set === set).map((u) => u.path))];
  return { set: files(true), read: files(false) };
}

/** The use of a key in short, its hint apart: "⚠ set by 2" and "read by 1". */
export function usageOf(k: StateKey | undefined): { warning?: string; text: string } {
  const { set, read } = filesOfKey(k);
  const reads = read.length > 0 ? `read by ${read.length}` : "";
  if (k?.hint === "set-twice") return { warning: `⚠ set by ${set.length}`, text: reads };
  if (k?.hint === "never-set") return { warning: "⚠ never set", text: reads };
  return { text: [set.length > 0 && `set by ${set.length}`, reads].filter(Boolean).join(" · ") || "not used" };
}

const blockName = (path: string) => path.slice(path.lastIndexOf("/") + 1).replace(/\.\w+\.yaml$/, "");

/** The files that set a key several files set: "Set by two workflows" and their names. */
export function settersOf(k: StateKey) {
  const files = [...new Set(k.uses.filter((u) => u.set && !u.computed).map((u) => u.path))];
  const what = files.every((f) => f.endsWith(".workflow.yaml")) ? "workflows" : "files";
  return { title: `Set by ${files.length === 2 ? "two" : files.length} ${what}`, names: files.map(blockName) };
}

const sources: Source[] = ["server", "tree", "saved", "runs"];
const loadList = shared(fetchState, ...sources);

/** The state for the fields of a step; null until it is loaded. */
export const useStateList = (): StateList | null => useLoad("", loadList, { on: sources, keep: { overErrors: true } }).data;

/** The environment a run of the shown file gets, for the value at the field of a key. */
export const RunEnvironment = createContext("");

/** Opens the state view with a key selected. */
export const openStateEvent = "runnel:open-state";
export const openState = (target: StateTarget) => window.dispatchEvent(new CustomEvent(openStateEvent, { detail: target }));
