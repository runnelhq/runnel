import { request } from "./request";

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

const target = (v: { environment: string; key: string }, query: Record<string, string> = {}) =>
  `/state/${encodeURIComponent(v.key)}?${new URLSearchParams({ environment: v.environment, ...query })}`;

export const fetchState = async () => (await request<{ values: StateValue[] }>("/state")).values;
export const fetchStateValue = (v: { environment: string; key: string }) => request<StateValue>(target(v));
export const saveStateValue = (v: StateValue, text: string) =>
  request<StateValue>(target(v), { method: "PUT", json: { text, rev: v.rev } });
export const deleteStateValue = (v: StateValue) => request<void>(target(v, { rev: String(v.rev) }), { method: "DELETE" });

/** The values of an environment (null: all) whose key contains the text, upper and lower case alike. */
export function filterState(values: StateValue[], environment: string | null, text: string): StateValue[] {
  const q = text.trim().toLowerCase();
  return values.filter((v) => (environment === null || v.environment === environment) && v.key.toLowerCase().includes(q));
}
