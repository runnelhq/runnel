/** Base path of the server API (docs/dev/API.md). */
export const apiBase = "/api/v1";

/** A request the server refused: its message, the HTTP status and what else it answered, e.g. problems. */
export class APIError extends Error {
  constructor(
    message: string,
    readonly status: number,
    /** The answer of the server; empty if it was no JSON, e.g. of a proxy in between. */
    readonly body: Record<string, unknown> = {},
  ) {
    super(message);
  }
}

export interface RequestOptions extends Pick<RequestInit, "headers" | "body" | "cache" | "signal"> {
  /** Default: POST with json, else GET. */
  method?: string;
  /** Sent as the JSON body. */
  json?: unknown;
}

/**
 * Sends a request to the API (path without apiBase) and returns the answer as it is, e.g. for a
 * file and its ETag. A refused request is an APIError; one that did not reach the server fails
 * with the error of fetch.
 */
export async function send(path: string, { method, json, headers, ...rest }: RequestOptions = {}): Promise<Response> {
  const sent = json === undefined ? {} : { body: JSON.stringify(json) };
  const type = json === undefined ? undefined : { "Content-Type": "application/json" };
  const res = await fetch(apiBase + path, { method: method ?? (json === undefined ? "GET" : "POST"), headers: { ...type, ...headers }, ...rest, ...sent });
  if (res.ok) return res;
  const body = ((await res.json().catch(() => null)) ?? {}) as Record<string, unknown>;
  throw new APIError(typeof body.error === "string" ? body.error : `${res.status} ${res.statusText}`, res.status, body);
}

/** Sends a request and returns the JSON the server answers with; nothing (undefined) for 204. */
export async function request<T>(path: string, options?: RequestOptions): Promise<T> {
  const res = await send(path, options);
  return res.status === 204 ? (undefined as T) : ((await res.json()) as T);
}
