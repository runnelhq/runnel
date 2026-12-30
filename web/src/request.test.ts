import { afterEach, expect, test, vi } from "vitest";
import { detectFields, DetectError } from "./workflow";
import { APIError, request, send } from "./request";
import { createTemplate } from "./templates";

/** The next request gets this answer; returns the calls of fetch. */
function answer(body: BodyInit | null, init?: ResponseInit) {
  const calls = vi.fn(() => Promise.resolve(new Response(body, init)));
  vi.stubGlobal("fetch", calls);
  return calls;
}
const json = (value: unknown, status = 200) => answer(JSON.stringify(value), { status, statusText: "Refused" });

afterEach(() => vi.unstubAllGlobals());

test("returns the JSON of the answer; nothing for 204", async () => {
  const calls = json({ name: "demo" });
  await expect(request("/project")).resolves.toEqual({ name: "demo" });
  expect(calls).toHaveBeenCalledWith("/api/v1/project", { method: "GET", headers: {} });

  answer(null, { status: 204 });
  await expect(request("/state/a", { method: "DELETE" })).resolves.toBeUndefined();
});

test("sends json as the body, with POST unless another method is given", async () => {
  const calls = json({});
  const signal = new AbortController().signal;
  await request("/copy", { json: { ids: ["a"] }, signal });
  await request("/state/a", { method: "PUT", json: { rev: 1 } });
  const headers = { "Content-Type": "application/json" };
  expect(calls).toHaveBeenNthCalledWith(1, "/api/v1/copy", { method: "POST", headers, signal, body: '{"ids":["a"]}' });
  expect(calls).toHaveBeenNthCalledWith(2, "/api/v1/state/a", { method: "PUT", headers, body: '{"rev":1}' });
});

test("keeps the headers and the body of a file", async () => {
  const calls = answer(null, { headers: { ETag: '"2"' } });
  const res = await send("/files/a.csv", { method: "PUT", headers: { "If-Match": '"1"' }, body: "a;b" });
  expect(res.headers.get("ETag")).toBe('"2"');
  expect(calls).toHaveBeenCalledWith("/api/v1/files/a.csv", { method: "PUT", headers: { "If-Match": '"1"' }, body: "a;b" });
});

test("a refused request has the message, the status and the rest of the answer", async () => {
  json({ error: "the workflow has problems", problems: [{ message: "no start" }] }, 422);
  const err = await request("/runs", { json: {} }).catch((e: unknown) => e);
  expect(err).toBeInstanceOf(APIError);
  expect(err).toMatchObject({ message: "the workflow has problems", status: 422, body: { problems: [{ message: "no start" }] } });
});

test("without JSON or without a message, the status is the message", async () => {
  for (const body of ["<html>Bad gateway</html>", "", "null", '{"error":{}}']) {
    answer(body, { status: 502, statusText: "Bad Gateway" });
    await expect(request("/project")).rejects.toMatchObject({ message: "502 Bad Gateway", status: 502 });
  }
});

test("a server that cannot be reached is no APIError", async () => {
  vi.stubGlobal("fetch", () => Promise.reject(new TypeError("Failed to fetch")));
  const err = await request("/project").catch((e: unknown) => e);
  expect(err).toBeInstanceOf(TypeError);
});

test("callers get what else a refused request answers", async () => {
  json({ error: "open data/a.csv: no such file", baseDir: "/demo" }, 422);
  const err = await detectFields("a.pipeline.yaml", "", "read").catch((e: unknown) => e);
  expect(err).toBeInstanceOf(DetectError);
  expect(err).toMatchObject({ message: "open data/a.csv: no such file", baseDir: "/demo" });

  // A conflict of a template is an answer, not an error.
  const conflict = { created: false, files: [], variables: [], conflicts: [{ path: "a", message: "exists" }] };
  json(conflict, 409);
  await expect(createTemplate("weather", "a", true)).resolves.toEqual(conflict);
});
