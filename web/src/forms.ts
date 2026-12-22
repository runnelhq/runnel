import { useCallback, useEffect, useState } from "react";
import { apiBase } from "./api";
import type { FieldValue } from "./components/properties/types";
import { APIError } from "./files";

/**
 * The forms of files with metadata (S39c2a, E20a): POST /forms/edit reads the fields of a
 * connection or trigger from the text and sets one of them, changing only its line.
 */

/** An entry of a mapping; its value may be a mapping again (with.auth: { hmac: { … } }, E24a). */
export interface MapEntry {
  key: string;
  value: string | number | MapEntry[];
}

/** A change of one field: e.g. description, type, with.<name>, params.<NAME> or with.auth.hmac.<name>. */
export interface FieldChange {
  field: string;
  /** A list of texts, e.g. with.status of an after trigger (S74d). */
  value?: FieldValue | string[];
  map?: MapEntry[];
}

/** A connection as the form reads it. */
export interface ConnectionData {
  name: string;
  type: string;
  description?: string;
  with: Record<string, unknown>;
}

/** A trigger as the form reads it (E20a); schedule for cron: in words and the next times. */
export interface TriggerData {
  name: string;
  type: string;
  description?: string;
  /** What the trigger starts, by name (ADR 0032): a workflow or a pipeline. */
  workflow?: string;
  pipeline?: string;
  environment?: string;
  enabled?: boolean;
  params: Record<string, unknown>;
  with: Record<string, unknown>;
  schedule?: { text?: string; next: string[] };
}

/** An environment or project.yaml as the form reads it (E20b); secrets only by name. */
export interface SettingsData {
  name: string;
  description?: string;
  defaultEnvironment?: string;
  variables: Record<string, unknown>;
  secretStore?: string;
  secrets: string[];
  settings?: Record<string, unknown>;
}

export interface FormResult {
  content: string;
  connection?: ConnectionData;
  trigger?: TriggerData;
  environment?: SettingsData;
  project?: SettingsData;
  /** Fields under with: a new type of a trigger removed. */
  removed?: string[];
}

export async function editForm(path: string, content: string, set?: FieldChange): Promise<FormResult> {
  const res = await fetch(`${apiBase}/forms/edit`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ path, content, set }),
  });
  const body = await res.json();
  if (!res.ok) throw new APIError(body.error ?? res.statusText, res.status);
  return body as FormResult;
}

/** useForm reads the form of a file from its text, again after every change (also undo or the YAML view); null: not readable. */
export function useForm(path: string, text: string): FormResult | null | undefined {
  const [data, setData] = useState<FormResult | null | undefined>(undefined);
  useEffect(() => {
    let live = true;
    const t = setTimeout(() => {
      editForm(path, text).then(
        (r) => live && setData(r),
        () => live && setData(null),
      );
    }, 150);
    return () => {
      live = false;
      clearTimeout(t);
    };
  }, [path, text]);
  return data;
}

/** A trigger as GET /triggers lists it, with its next and last time on the server. */
export interface TriggerInfo {
  name: string;
  file: string;
  type: string;
  /** The workflow or pipeline it starts, by name (ADR 0032). */
  workflow?: string;
  pipeline?: string;
  /** The file of the workflow or pipeline ("" if unknown). */
  target: string;
  enabled: boolean;
  next?: string;
  /** parent: the run whose end started it (after triggers, S74d). */
  last?: { time: string; runId?: string; skipped?: boolean; error?: string; parent?: string };
  /** The run an after trigger waits for: workflow or pipeline by name, the states that start it (S74d). */
  after?: { workflow?: string; pipeline?: string; status: string[] };
}

/** The answer of GET /triggers; off: the server starts no runs of them (runnel serve --no-triggers, E37). */
export interface TriggersInfo {
  triggers: TriggerInfo[];
  http?: string;
  off?: boolean;
}

/** useTriggers loads the triggers of the server (S37), again whenever key changes; null while loading or on an error. */
export function useTriggers(key?: unknown): TriggersInfo | null {
  const [info, setInfo] = useState<TriggersInfo | null>(null);
  useEffect(() => {
    let live = true;
    fetch(`${apiBase}/triggers`)
      .then((r) => (r.ok ? (r.json() as Promise<TriggersInfo>) : Promise.reject(new Error(r.statusText))))
      .then((v) => live && setInfo(v), () => live && setInfo(null));
    return () => {
      live = false;
    };
  }, [key]);
  return info;
}

/** Run of a trigger (E20a, E48): starts the target of the saved trigger with its environment and parameters. */
export async function runTriggerTarget(trigger: string): Promise<{ id: string; target: string }> {
  const res = await fetch(`${apiBase}/runs`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ trigger }),
  });
  const body = (await res.json()) as { id?: string; path?: string; error?: string; problems?: { message: string }[] };
  if (!res.ok || !body.id) throw new Error(body.problems?.[0]?.message ?? body.error ?? res.statusText);
  return { id: body.id, target: body.path ?? "" };
}

/** The edits of a file one after the other (useDocument's runEdit); saving waits for them. */
export type RunEdit = (change: (text: string) => Promise<string>, field?: string, onError?: (message: string) => void, retryKey?: string) => Promise<string | null>;

/**
 * useFormChange applies changes of a form one after another, each to the text the one
 * before returned: two quick changes (e.g. leaving a field by choosing in another) must
 * not both start from the same text, or the second would undo the first. They go through
 * the edits of the file, so that saving waits for them (#556).
 */
export function useFormChange(path: string, runEdit: RunEdit, onError: (message: string) => void) {
  return useCallback(
    async (c: FieldChange): Promise<FormResult | null> => {
      let result: FormResult | null = null;
      const next = await runEdit(
        async (text) => {
          result = await editForm(path, text, c);
          return result.content;
        },
        undefined,
        onError,
        `form:${c.field}`,
      );
      return next === null ? null : result;
    },
    [path, runEdit, onError],
  );
}
