import { useEffect, useState } from "react";
import { apiBase } from "./api";
import type { Schema } from "./catalog";
import { blockKindOf, blockName, fetchFile } from "./files";
import type { Problem } from "./workflow";

/**
 * Help for project.yaml, environments and triggers (E18b, mockup E18): the fields of the
 * file kind from its schema (S58), which of them the file already has, inserting a field
 * at the right place, and the variables of the project (E18a).
 */

/** File kinds with a reference: their schemas come from GET /schemas/{kind}. */
export type ReferenceKind = "project" | "environment" | "trigger" | "connection" | "test";

const schemas = new Map<ReferenceKind, Promise<Schema>>();

/** useSchema loads the schema of a file kind once per page (null: none). */
export function useSchema(kind: ReferenceKind | null): Schema | null {
  const [schema, setSchema] = useState<Schema | null>(null);
  useEffect(() => {
    if (!kind) return setSchema(null);
    let p = schemas.get(kind);
    if (!p) {
      p = fetch(`${apiBase}/schemas/${kind}`).then((r) => (r.ok ? (r.json() as Promise<Schema>) : Promise.reject(new Error(r.statusText))));
      p.catch(() => schemas.delete(kind));
      schemas.set(kind, p);
    }
    let live = true;
    p.then((s) => live && setSchema(s), () => live && setSchema(null));
    return () => {
      live = false;
    };
  }, [kind]);
  return schema;
}

/** A connection of the project as GET /connections returns it. */
export interface ConnectionInfo {
  name: string;
  type: string;
  file: string;
}

/** useConnections loads the connections of the project (null while loading or on an error), again whenever key changes. */
export function useConnections(key?: unknown): ConnectionInfo[] | null {
  const [list, setList] = useState<ConnectionInfo[] | null>(null);
  useEffect(() => {
    let live = true;
    fetch(`${apiBase}/connections`)
      .then((r) => (r.ok ? (r.json() as Promise<{ connections: ConnectionInfo[] }>) : Promise.reject(new Error(r.statusText))))
      .then((v) => live && setList(v.connections), () => live && setList(null));
    return () => {
      live = false;
    };
  }, [key]);
  return list;
}

/** A secret of the project as GET /secrets returns it (S39c1, S39g1): never a value. */
export interface SecretInfo {
  name: string;
  /** The store named in the reference (${secret:env/NAME}); empty for the default store. */
  store?: string;
  /** neededBy: the workflows and pipelines whose run reaches the file (a connection, a called pipeline); only for missing values. */
  uses: { file: string; line: number; column: number; neededBy?: string[] }[];
  /** By environment ("" without environments): where it comes from, whether it is set, when a local value changed. */
  environments: Record<string, SecretState>;
}

export interface SecretState {
  store: string;
  state: "set" | "missing" | "unavailable";
  updated?: string;
}

export interface SecretsInfo {
  environments: string[];
  secrets: SecretInfo[];
  /** Set in an environment, project.yaml or the local store, but not named by any file yet. */
  available?: SecretInfo[];
  truncated?: boolean;
  /** The local store of this server (S39g1): whose it is, why the editor may not change it, why it cannot be read, values no file uses. */
  local?: { store: "user" | "service"; readOnly?: string; error?: string; unused: { name: string; updated: string }[] };
}

// Set and delete change the states everywhere: every useSecrets loads again.
let secretsTick = 0;
const secretsListeners = new Set<(tick: number) => void>();

/** reloadSecrets makes every useSecrets load again, e.g. after setting a value or "Check again". */
export function reloadSecrets() {
  secretsTick++;
  secretsListeners.forEach((l) => l(secretsTick));
}

/** useSecrets loads the secrets of the project and their state per environment, again whenever key changes or after reloadSecrets. */
export function useSecrets(key?: unknown): SecretsInfo | null {
  const [info, setInfo] = useState<SecretsInfo | null>(null);
  const [tick, setTick] = useState(secretsTick);
  useEffect(() => {
    secretsListeners.add(setTick);
    return () => void secretsListeners.delete(setTick);
  }, []);
  useEffect(() => {
    let live = true;
    fetch(`${apiBase}/secrets`)
      .then((r) => (r.ok ? (r.json() as Promise<SecretsInfo>) : Promise.reject(new Error(r.statusText))))
      .then((v) => live && setInfo(v), () => live && setInfo(null));
    return () => {
      live = false;
    };
  }, [key, tick]);
  return info;
}

/**
 * changeSecret sets (value) or deletes (null) the value of a secret in the local store of the
 * project (PUT/DELETE /secrets/{name}, S39g1); the error carries the message of the server.
 */
export async function changeSecret(name: string, value: string | null, where: { environment?: string; store?: string }): Promise<void> {
  const url = `${apiBase}/secrets/${encodeURIComponent(name)}`;
  const body: Record<string, string> = value === null ? {} : { value };
  if (where.store) body.store = where.store;
  else if (where.environment) body.environment = where.environment;
  const res = await fetch(url, value === null ? { method: "DELETE" } : { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  if (!res.ok) {
    const err = (await res.json().catch(() => ({}))) as { error?: string };
    throw new Error(err.error ?? `${res.status} ${res.statusText}`);
  }
  reloadSecrets();
}

/** Missing values: secret and environment pairs where a used secret is not set (the ⚠ count of project.yaml, mockup S39f). */
export const missingSecrets = (info: SecretsInfo | null) =>
  (info?.secrets ?? []).reduce((n, s) => n + Object.values(s.environments).filter((e) => e.state === "missing").length, 0);

/**
 * The secrets of the local store that a run of path needs and that have no value (E32c2,
 * mockup E32b, state created): used in the file itself, in a file its run reaches (a connection
 * of a step, a called workflow, pipeline or composite action) or in a trigger that starts it. One
 * warning per secret and file, at its first use, with the environments that miss it.
 */
export function secretProblems(info: SecretsInfo | null, targets: Map<string, string>, path: string): Problem[] {
  if (!info) return [];
  const self = `${blockKindOf(path)}:${blockName(path)}`;
  const files = new Set([path, ...[...targets].filter(([, t]) => t === self).map(([file]) => file)]);
  const out: Problem[] = [];
  for (const s of info.secrets) {
    const envs = Object.entries(s.environments).flatMap(([env, st]) => (st.state === "missing" && st.store === "local" ? [env] : []));
    if (envs.length === 0) continue;
    const seen = new Set<string>();
    for (const u of s.uses) {
      if (!(files.has(u.file) || u.neededBy?.includes(path)) || seen.has(u.file)) continue;
      seen.add(u.file);
      const where = envs.filter(Boolean).join(", ");
      out.push({
        file: u.file,
        line: u.line,
        column: u.column,
        severity: "warning",
        message: `Secret ${s.name} is not set in the local secret store of this project${where ? ` (${where})` : ""}.`,
        secret: { name: s.name, env: envs[0] },
      });
    }
  }
  return out;
}

/**
 * What the triggers that use a secret without a value start ("workflow:<name>" or
 * "pipeline:<name>", by their file), read from their files: the server does not load a
 * trigger whose secret is missing, so /triggers does not list it (E32c2).
 */
export function useTriggerTargets(info: SecretsInfo | null): Map<string, string> {
  const files = [
    ...new Set(
      (info?.secrets ?? [])
        .filter((s) => Object.values(s.environments).some((e) => e.state === "missing"))
        .flatMap((s) => s.uses.map((u) => u.file))
        .filter((f) => blockKindOf(f) === "trigger"),
    ),
  ].sort();
  const key = files.join("\n");
  const [targets, setTargets] = useState<Map<string, string>>(new Map());
  useEffect(() => {
    let live = true;
    void Promise.all(
      key.split("\n").filter(Boolean).map(async (file) => {
        const text = await fetchFile(file).then((f) => f.text, () => "");
        const m = /^(workflow|pipeline):\s*["']?([a-z][a-z0-9-]*)/m.exec(text);
        return [file, m ? `${m[1]}:${m[2]}` : ""] as const;
      }),
    ).then((pairs) => live && setTargets(new Map(pairs)));
    return () => {
      live = false;
    };
  }, [key, info]);
  return targets;
}

// "Set secret…" in the problems of a file (E32c2) asks the editor, which holds the dialog.
export const setSecretEvent = "runnel:set-secret";

export function askSetSecret(secret: { name: string; env: string }) {
  window.dispatchEvent(new CustomEvent(setSecretEvent, { detail: secret }));
}

/**
 * Opening a file or the overview of the secrets from a secret field (mockup S39f): the
 * field sits deep in forms, so it asks the editor by an event of the window.
 */
export const openFileEvent = "runnel:open-file";
let secretsRequested = false;

/** Asks an open project.yaml to show its section "Secrets". */
export const secretsOverviewEvent = "runnel:secrets-overview";

/** line: the line to show, e.g. of a variable (E57b). */
export function openFile(path: string, line?: number) {
  window.dispatchEvent(new CustomEvent(openFileEvent, { detail: { path, line } }));
}

/** openSecretsOverview opens project.yaml as a form at its section "Secrets". */
export function openSecretsOverview() {
  secretsRequested = true;
  openFile("project.yaml");
  window.dispatchEvent(new Event(secretsOverviewEvent));
}

/** takeSecretsRequest says once whether the overview was asked for. */
export function takeSecretsRequest() {
  const r = secretsRequested;
  secretsRequested = false;
  return r;
}

/** A variable of the project as GET /variables returns it (E18a). */
export interface VariableInfo {
  name: string;
  project: VariableValue | null;
  environments: Record<string, VariableValue>;
  uses: { file: string; line: number; column: number; parameter?: boolean; default?: boolean }[];
}

export interface VariableValue {
  value: string;
  file: string;
  line: number;
}

export interface VariablesInfo {
  environments: string[];
  defaultEnvironment?: string;
  variables: VariableInfo[];
  truncated?: boolean;
}

/** useVariables loads the variables of the project, again whenever key changes. */
export function useVariables(key: unknown): VariablesInfo | null {
  const [info, setInfo] = useState<VariablesInfo | null>(null);
  useEffect(() => {
    let live = true;
    fetch(`${apiBase}/variables`)
      .then((r) => (r.ok ? (r.json() as Promise<VariablesInfo>) : Promise.reject(new Error(r.statusText))))
      .then((v) => live && setInfo(v), () => live && setInfo(null));
    return () => {
      live = false;
    };
  }, [key]);
  return info;
}

/** Whether a variable is used without being set for an environment (warning ⚠). */
export function missingIn(v: VariableInfo, env: string): boolean {
  return !v.project && !v.environments[env] && v.uses.some((u) => !u.parameter && !u.default);
}

/**
 * Trigger types, for texts only: which fields belong to a type comes from the variants of
 * the schema (model.TriggerFields); the trigger schema names the types in the enum of type.
 */
export const triggerTypes = ["cron", "interval", "file", "http", "after", "mail"];

/**
 * typesOf returns the trigger types a description names at the start of its parts
 * (separated by "; ") before a colon, e.g. "cron, interval: …" or "file: …; http: …";
 * shortText leaves them out.
 */
function typesOf(description = ""): string[] {
  const out = new Set<string>();
  for (const part of description.split("; ")) {
    const head = part.split(":")[0];
    for (const word of head.split(/[\s,]+/)) if (triggerTypes.includes(word)) out.add(word);
  }
  return [...out];
}

/** The description without the leading type names, for the short text of a field. */
export function shortText(description = ""): string {
  const first = description.split("; ")[0];
  const i = first.indexOf(":");
  const text = i > 0 && typesOf(first.slice(0, i)).length > 0 ? first.slice(i + 1).trim() : first;
  return text.charAt(0).toUpperCase() + text.slice(1);
}

/** A label for the type of a field: text, number, yes/no, choice, list, map, object, duration. */
export function typeLabel(s: Schema): string {
  if (s.enum) return "choice";
  if (s.format === "runnel-duration") return "duration";
  switch (s.type) {
    case "boolean":
      return "yes/no";
    case "integer":
    case "number":
      return "number";
    case "array":
      return "list";
    case "object":
      return s.properties ? "object" : "map";
    case "string":
      return "text";
  }
  return "value";
}

const keyLine = /^( *)([A-Za-z_][\w-]*):(.*)$/;

/**
 * fieldLines returns the line (1-based) of every key of the file: top-level keys by name,
 * keys below as "parent.key" (e.g. "with.schedule", "variables.BASE"), deeper ones with
 * their whole path (e.g. "with.auth.hmac.header", E24a); each level indented by two spaces.
 */
export function fieldLines(text: string): Map<string, number> {
  const out = new Map<string, number>();
  let path: string[] = [];
  text.split(/\r?\n/).forEach((line, i) => {
    const m = keyLine.exec(line);
    if (!m || m[1].length % 2 !== 0 || m[1].length / 2 > path.length) return;
    path = [...path.slice(0, m[1].length / 2), m[2]];
    const key = path.join(".");
    if (!out.has(key)) out.set(key, i + 1);
  });
  return out;
}

/** The result of inserting a field: the new text and the part to select (1-based line, columns from 0). */
export interface Inserted {
  text: string;
  line: number;
  from: number;
  to: number;
}

/** The value written for a new field: an example, the default, the first allowed value, or empty. */
export function placeholder(s: Schema): string {
  const v = s.examples?.[0] ?? s.default ?? s.enum?.[0];
  if (v === undefined || v === null) return s.type === "string" || !s.type ? '""' : "";
  const text = String(v);
  // Plain only where YAML reads it back as the same text: no ": " or ":" at the end (a map), no word YAML reads as another type.
  const plain = /^[\w./-][\w ./:-]*$/.test(text) && !/:( |$)/.test(text) && !/^(true|false|yes|no|null|~)$/i.test(text);
  return plain && typeof v === "string" ? text : JSON.stringify(v);
}

/** A key whose map is written in one line, e.g. with: { a: 1 } # comment. */
const flowMap = /^(\s*[\w-]+:\s*\{)(.*)(\}\s*(?:#.*)?)$/;

/**
 * insertField adds "key: value" to the file: at the top level (parent empty) after the
 * last top-level block, or as the last entry of the block parent (created if missing).
 * Objects and maps get an empty indented line to type into. The value (or the empty line)
 * is selected. A block written in one line ({ a: 1 }) gets the field before its "}".
 */
export function insertField(text: string, parent: string, key: string, schema: Schema): Inserted {
  const eol = text.includes("\r\n") ? "\r\n" : "\n";
  const lines = text.replace(/\r?\n$/, "").split(/\r?\n/);
  const block = schema.type === "object" || schema.type === "array";
  // A deeper parent (e.g. with.auth.hmac, E24a): its line from fieldLines.
  const deep = parent.includes(".") ? fieldLines(text).get(parent) : undefined;
  const indent = deep ? (/^ */.exec(lines[deep - 1])?.[0] ?? "") + "  " : parent ? "  " : "";
  const value = block ? "" : placeholder(schema);
  const added = block ? [`${indent}${key}:`, `${indent}  ${schema.type === "array" ? "- " : ""}`] : [`${indent}${key}: ${value}`];
  let at = lines.length; // index to insert before
  if (parent) {
    const start = deep ? deep - 1 : lines.findIndex((l) => l.startsWith(`${parent}:`));
    if (start < 0) {
      added.unshift(`${parent}:`);
    } else {
      const flow = flowMap.exec(lines[start]);
      if (flow) {
        const [, open, content, close] = flow;
        const inner = content.trim().replace(/,$/, "");
        const text = !block ? value : schema.type === "array" ? "[]" : "{}";
        const before = `${open} ${inner}${inner && ", "}${key}: `;
        lines[start] = `${before}${text} ${close}`;
        const quoted = block || value === '""';
        const from = before.length + (quoted ? 1 : 0);
        return { text: lines.join(eol) + eol, line: start + 1, from, to: quoted ? from : before.length + text.length };
      }
      at = start + 1;
      const inside = (l: string) => (deep ? l.startsWith(indent) : /^\s+\S/.test(l));
      while (at < lines.length && (inside(lines[at]) || lines[at].trim() === "")) at++;
      while (at > start + 1 && lines[at - 1].trim() === "") at--;
    }
  }
  lines.splice(at, 0, ...added);
  const last = at + added.length; // 1-based line of the last added line
  const lastText = lines[last - 1];
  const from = block ? lastText.length : lastText.length - value.length + (value === '""' ? 1 : 0);
  const to = block ? lastText.length : value === '""' ? from : lastText.length;
  return { text: lines.join(eol) + eol, line: last, from, to };
}
