import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { APIError } from "./request";
import { askAgain, createRun, maxLogLines, StartError, type EventStream, type RunView } from "./run";
import type { RunDetail } from "./runs";
import type { Workflow } from "./workflow";

const time = "2026-01-02T03:04:05.000Z";
const workflow = { name: "import", kind: "workflow", actions: [{ id: "a", type: "core.start" }, { id: "b", type: "core.log" }], links: [{ from: "a", to: "b" }] } as unknown as Workflow;

/** Lets everything run that waits for no answer. */
const settled = () => vi.advanceTimersByTimeAsync(0);
function later<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((a, b) => ([resolve, reject] = [a, b]));
  return { promise, resolve, reject };
}

/** The event stream of the browser as the test plays it. */
class Stream implements EventStream {
  readyState = 1;
  onopen: EventSource["onopen"] = null;
  private handlers = new Map<string, (e: MessageEvent) => void>();
  private last = 0;
  constructor(readonly url: string) {}
  addEventListener(kind: string, handle: unknown) {
    this.handlers.set(kind, handle as (e: MessageEvent) => void);
  }
  close() {
    this.readyState = 2;
  }
  open() {
    this.onopen?.call(this as unknown as EventSource, {} as Event);
  }
  /** An event of the server; a closed stream gets none, unless it was already on its way (late). */
  send(kind: string, ev: object = {}, id = ++this.last, late = false) {
    if (this.readyState === 2 && !late) throw new Error(`${kind} on a closed stream`);
    this.last = id;
    this.handlers.get(kind)?.({ data: JSON.stringify({ kind, time, ...ev }), lastEventId: String(id) } as MessageEvent);
  }
}

const json = (status: number, body: unknown) => new Response(typeof body === "string" ? body : JSON.stringify(body), { status, statusText: "Text" });
const stored = (d: Partial<RunDetail> = {}) =>
  ({
    id: "1",
    kind: "workflow",
    name: "import",
    status: "succeeded",
    startedAt: time,
    durationMs: 70,
    actions: [{ id: "a", type: "core.start", status: "succeeded", runs: 1, finishedAt: time }, { id: "b", type: "core.log", status: "skipped", runs: 0 }],
    log: [{ time: "2026-01-02T03:04:05Z", level: "info", message: "stored" }],
    ...d,
  }) as RunDetail;

function setup() {
  const streams: Stream[] = [];
  const views: (RunView | null)[] = [];
  const io = {
    openEvents: vi.fn((url: string) => {
      streams.push(new Stream(url));
      return streams.at(-1)!;
    }),
    fetchRun: vi.fn((_id: string) => Promise.resolve(stored())),
    post: vi.fn((_url: string, _body?: unknown) => Promise.resolve(json(202, { id: "1", environment: "dev" }))),
  };
  const runs = createRun("w.yaml", io, (r) => views.push(r));
  runs.setActive(true);
  return { runs, io, streams, views, now: () => views.at(-1) ?? null, stream: () => streams.at(-1)!, openStreams: () => streams.filter((s) => s.readyState !== 2).length };
}
async function started() {
  const s = setup();
  await s.runs.start({ environment: "", params: {} }, workflow);
  s.stream().open();
  return s;
}
const statuses = (r: RunView | null) => [r?.status, ...Object.values(r?.actions ?? {}).map((a) => a.status)];

beforeEach(() => void vi.useFakeTimers());
afterEach(() => void vi.useRealTimers());

test("a run starts with its settings and is followed from its first event on", async () => {
  const { runs, io, now, stream } = setup();
  expect(await runs.start({ environment: "test", params: { a: "1", b: "" } }, workflow)).toBe("1");
  expect(io.post).toHaveBeenCalledWith("/api/v1/runs", { path: "w.yaml", environment: "test", params: { a: "1" } });
  expect(stream().url).toBe("/api/v1/events?run=1&since=0");
  expect(statuses(now())).toEqual(["running", "pending", "pending"]);
  expect(now()?.environment).toBe("dev"); // the one the server chose
});

test("events give status, times, counts, rows of the links and the log", async () => {
  const { stream, now } = await started();
  const s = stream();
  s.send("run.started");
  s.send("action.started", { actionId: "a", actionType: "core.start" });
  expect(now()?.actions.a).toEqual({ status: "running", started: Date.parse(time) });
  s.send("log", { actionId: "a", level: "warn", message: "hello" });
  s.send("action.finished", { actionId: "a", status: "succeeded", durationMs: 1200, counts: { read: 2, written: 1 }, linkRows: { 0: 1 } });
  s.send("action.waiting", { actionId: "b", message: "waits" });
  expect(now()?.actions.b.status).toBe("waiting");
  s.send("action.skipped", { actionId: "b", message: "no" });
  s.send("run.finished", { status: "failed", durationMs: 1300, error: "bad", outputs: { n: 1, s: "x" } });
  expect(now()).toMatchObject({ status: "failed", durationMs: 1300, error: "bad", linkRows: { 0: 1 } });
  expect(now()?.actions.a).toMatchObject({ status: "succeeded", durationMs: 1200, counts: { read: 2, written: 1 }, finished: Date.parse(time) });
  expect(now()?.actions.b).toMatchObject({ status: "skipped", reason: "no" });
  expect(now()?.log.map((l) => `${l.level} ${l.actionId ?? "-"} ${l.message}`)).toEqual([
    'info - workflow "import" started (environment dev)',
    "debug a started (core.start)",
    "warn a hello",
    "debug a read 2, written 1 in 1.2 s",
    "debug b waits",
    "debug b skipped (no)",
    "info - output n = 1",
    "info - output s = x",
    'error - workflow "import" failed after 1.3 s: bad',
  ]);
  expect(s.readyState).toBe(2);
});

test("an action that runs again shows no result of the time before", async () => {
  const { stream, now } = await started();
  stream().send("action.finished", { actionId: "a", status: "failed", durationMs: 5, error: "x" });
  stream().send("action.started", { actionId: "a" });
  expect(now()?.actions.a).toMatchObject({ status: "running", durationMs: undefined, error: undefined });
});

test("the log keeps a limited number of lines", async () => {
  const { stream, now } = await started();
  for (let i = 0; i < maxLogLines + 3; i++) stream().send("log", { message: String(i) });
  expect(now()?.log).toHaveLength(maxLogLines);
  expect(now()?.log[0].message).toBe("3");
});

test("at the end, running actions were cancelled and the rest skipped", async () => {
  const { stream, now } = await started();
  stream().send("action.started", { actionId: "a" });
  stream().send("run.finished", { status: "cancelled" });
  expect(statuses(now())).toEqual(["cancelled", "cancelled", "skipped"]);
});

test("another tab: the stream closes, and goes on after the last event", async () => {
  const { runs, io, stream, streams, now, openStreams } = await started();
  stream().send("log", { message: "one" }, 7);
  runs.close();
  runs.setActive(false);
  expect(openStreams()).toBe(0);
  runs.setActive(true);
  expect(stream().url).toBe("/api/v1/events?run=1&since=7");
  io.fetchRun.mockResolvedValueOnce(stored({ status: "running" }));
  stream().open();
  await settled();
  expect(io.fetchRun).toHaveBeenCalledTimes(1); // it may have ended meanwhile
  stream().send("log", { message: "two" }, 8);
  expect(now()?.log.map((l) => l.message)).toEqual(["one", "two"]);
  expect(streams).toHaveLength(2);
});

test("a run started for a tab in the background is followed once the tab is active", async () => {
  const { runs, streams, stream } = setup();
  runs.close();
  runs.setActive(false);
  await runs.start({ environment: "", params: {} }, workflow);
  expect(streams).toHaveLength(0);
  runs.setActive(true);
  expect(stream().url).toContain("since=0");
});

test("a tab closed while its run starts opens no stream", async () => {
  const { runs, io, streams } = setup();
  const answer = later<Response>();
  io.post.mockReturnValueOnce(answer.promise);
  const start = runs.start({ environment: "", params: {} }, workflow);
  runs.close();
  answer.resolve(json(202, { id: "1" }));
  expect(await start).toBe("1");
  expect(streams).toHaveLength(0);
});

test("a run that ended is not followed again", async () => {
  const { runs, stream, streams } = await started();
  stream().send("run.finished", { status: "succeeded" });
  runs.setActive(false);
  runs.setActive(true);
  expect(streams).toHaveLength(1);
});

test("a run that ended while the connection was lost is shown as stored", async () => {
  const { stream, now } = await started();
  stream().send("action.started", { actionId: "a" });
  stream().open(); // the browser connected again
  await settled();
  expect(statuses(now())).toEqual(["succeeded", "succeeded", "skipped"]);
  expect(now()?.log).toEqual([{ time, level: "info", message: "stored" }]);
  expect(stream().readyState).toBe(2);
});

test("after lost events, the server is asked until the run has ended", async () => {
  const { io, stream, now } = await started();
  io.fetchRun.mockResolvedValue(stored({ status: "running" }));
  stream().send("reset");
  await settled();
  expect(io.fetchRun).toHaveBeenCalledTimes(1);
  await vi.advanceTimersByTimeAsync(askAgain - 1);
  expect(io.fetchRun).toHaveBeenCalledTimes(1);
  io.fetchRun.mockResolvedValue(stored({ status: "failed", error: "crash" }));
  await vi.advanceTimersByTimeAsync(1);
  expect(now()).toMatchObject({ status: "failed", error: "crash" });
  await vi.advanceTimersByTimeAsync(10 * askAgain);
  expect(io.fetchRun).toHaveBeenCalledTimes(2);
});

test("events lost several times do not multiply the questions", async () => {
  const { io, stream } = await started();
  io.fetchRun.mockResolvedValue(stored({ status: "running" }));
  for (let i = 0; i < 5; i++) stream().send("reset");
  await settled();
  io.fetchRun.mockClear();
  await vi.advanceTimersByTimeAsync(3 * askAgain);
  expect(io.fetchRun).toHaveBeenCalledTimes(3);
});

test("after lost events, the end of the run fetches what is missing", async () => {
  const { io, stream, now } = await started();
  io.fetchRun.mockRejectedValueOnce(new TypeError("Failed to fetch"));
  stream().send("reset");
  await settled();
  stream().send("run.finished", { status: "succeeded" });
  await settled();
  expect(now()?.log.map((l) => l.message)).toEqual(["stored"]);
});

test("an answer that comes after the end of the run does not replace its log", async () => {
  const { io, stream, now } = await started();
  const late = later<RunDetail>();
  io.fetchRun.mockReturnValueOnce(late.promise);
  stream().open();
  stream().send("run.finished", { status: "succeeded", durationMs: 100 });
  const before = now();
  late.resolve(stored());
  await settled();
  expect(now()).toBe(before);
});

test("the rows of the links come together from several transforms", async () => {
  const { stream, now } = await started();
  stream().send("action.finished", { actionId: "a", linkRows: { 0: 1 } });
  stream().send("action.finished", { actionId: "b", linkRows: { 1: 2 } });
  expect(now()?.linkRows).toEqual({ 0: 1, 1: 2 });
});

test("activating the tab again leaves one stream", async () => {
  const { runs, openStreams } = await started();
  runs.setActive(true);
  expect(openStreams()).toBe(1);
});

test("nobody asks for a run in a tab in the background", async () => {
  const { runs, io, stream } = await started();
  io.fetchRun.mockResolvedValue(stored({ status: "running" }));
  stream().send("reset");
  await settled();
  runs.close();
  runs.setActive(false);
  await vi.advanceTimersByTimeAsync(10 * askAgain);
  expect(io.fetchRun).toHaveBeenCalledTimes(1);
});

test("a server that no longer knows the run ends it; other errors change nothing", async () => {
  const { io, stream, now } = await started();
  stream().send("action.started", { actionId: "a" });
  for (const err of [new TypeError("Failed to fetch"), new APIError("starting", 503)]) {
    io.fetchRun.mockRejectedValueOnce(err);
    stream().open();
    await settled();
    expect(statuses(now())).toEqual(["running", "running", "pending"]);
  }
  io.fetchRun.mockRejectedValueOnce(new APIError("unknown run", 404));
  stream().open();
  await settled();
  expect(statuses(now())).toEqual(["cancelled", "cancelled", "skipped"]);
  expect(now()?.error).toContain("no longer knows this run");
  expect(stream().readyState).toBe(2);
});

test("an answer for a run no longer shown does not count", async () => {
  type Runs = ReturnType<typeof setup>["runs"];
  const others: [string, (r: Runs) => unknown, string | undefined][] = [
    ["a new run", (r) => r.start({ environment: "", params: {} }, workflow), "2"],
    ["a run of the history", (r) => r.show(stored({ id: "3" }), workflow), "3"],
    ["none", (r) => r.hide(), undefined],
  ];
  for (const [name, other, id] of others) {
    for (const answer of [stored({ error: "old" }), new APIError("unknown run", 404)]) {
      const { runs, io, stream, now } = await started();
      const first = stream();
      const late = later<RunDetail>();
      io.fetchRun.mockReturnValueOnce(late.promise);
      first.open();
      io.post.mockResolvedValueOnce(json(202, { id: "2" }));
      await other(runs);
      expect(first.readyState, name).toBe(2);
      const before = now();
      if (answer instanceof Error) late.reject(answer);
      else late.resolve(answer);
      first.send("log", { message: "late" }, 99, true);
      await settled();
      expect(now(), name).toBe(before);
      expect(now()?.id, name).toBe(id);
    }
  }
});

test("a run of the history: an ended one as stored, a running one is followed", () => {
  const { runs, streams, stream, now } = setup();
  const mapping = { run: "9", path: "p.yaml", action: "m" };
  runs.show(stored({ trigger: "nightly", params: { a: "1" } }), workflow, mapping);
  expect(now()).toMatchObject({ status: "succeeded", history: { trigger: "nightly", params: { a: "1" }, mapping } });
  expect(streams).toHaveLength(0);
  runs.show(stored({ id: "4", status: "running", trigger: "nightly" }), workflow);
  expect(stream().url).toContain("run=4&since=0");
  expect(now()).toMatchObject({ status: "running", history: { trigger: "nightly" } });
});

test("a run that cannot start says why and leaves the run shown", async () => {
  const { runs, io, now } = await started();
  const before = now();
  const problems = [{ message: "bad", severity: "error" }];
  const settings = { environment: "", params: {} };
  io.post.mockResolvedValueOnce(json(422, { error: "the workflow has errors", problems }));
  await expect(runs.start(settings, workflow)).rejects.toMatchObject({ message: "the workflow has errors", status: 422, problems });
  io.post.mockResolvedValueOnce(json(502, "<html>"));
  const err = await runs.start(settings, workflow).catch((e: unknown) => e);
  expect(err).toBeInstanceOf(StartError);
  expect(err).toMatchObject({ message: "502 Text", status: 502, problems: [] });
  expect(now()).toBe(before);
});

test("cancelling asks the server; a run that has just finished is no error", async () => {
  const { runs, io, stream } = await started();
  io.post.mockClear();
  io.post.mockResolvedValueOnce(json(202, {}));
  await runs.cancel();
  expect(io.post.mock.calls).toEqual([["/api/v1/runs/1/cancel"]]);
  io.post.mockResolvedValueOnce(json(409, { error: "has ended" }));
  await runs.cancel();
  io.post.mockResolvedValueOnce(json(500, "oops"));
  await expect(runs.cancel()).rejects.toThrow("500 Text");
  io.post.mockResolvedValueOnce(json(403, { error: "not allowed" }));
  await expect(runs.cancel()).rejects.toThrow("not allowed");
  stream().send("run.finished", { status: "succeeded" });
  await runs.cancel();
  expect(io.post).toHaveBeenCalledTimes(4);
});
