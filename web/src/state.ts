import { apiBase } from "./api";
import { APIError } from "./files";

/**
 * The state of the project between runs (ADR 0036, mockup S104c2): GET /state for the list, GET, PUT and DELETE
 * /state/{key} for a value.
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

export const stateId = (v: { environment: string; key: string }) => `${v.environment}/${v.key}`;

async function call<T>(target: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`${apiBase}/state${target}`, init);
  if (res.status === 204) return undefined as T;
  const body = (await res.json().catch(() => ({}))) as T & { error?: string };
  if (!res.ok) throw new APIError(body.error ?? `${res.status} ${res.statusText}`, res.status);
  return body;
}

const target = (v: { environment: string; key: string }, query: Record<string, string> = {}) =>
  `/${encodeURIComponent(v.key)}?${new URLSearchParams({ environment: v.environment, ...query })}`;

export const fetchState = async () => (await call<{ values: StateValue[] }>("")).values;
export const fetchStateValue = (v: { environment: string; key: string }) => call<StateValue>(target(v));
export const saveStateValue = (v: StateValue, text: string) =>
  call<StateValue>(target(v), { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ text, rev: v.rev }) });
export const deleteStateValue = (v: StateValue) => call<void>(target(v, { rev: String(v.rev) }), { method: "DELETE" });

/** The values of an environment (null: all) whose key contains the text, upper and lower case alike. */
export function filterState(values: StateValue[], environment: string | null, text: string): StateValue[] {
  const q = text.trim().toLowerCase();
  return values.filter((v) => (environment === null || v.environment === environment) && v.key.toLowerCase().includes(q));
}
