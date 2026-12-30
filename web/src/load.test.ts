import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { reload, reloads, shared, startLoad, type Keep, type Loaded } from "./load";

/** An answer that comes when the test says so. */
function later<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((ok, no) => ((resolve = ok), (reject = no)));
  return { promise, resolve, reject };
}

/** The state of a component; load starts loading like useLoad does. */
function state(keep: Keep = {}) {
  let now: Loaded<string> | null = null;
  return {
    now: () => now,
    load: (key: string, load: () => Promise<string>, delay = 0) => startLoad<string>(key, load, (change) => (now = change(now)), keep, delay),
  };
}
const settled = () => new Promise((r) => setTimeout(r));

describe("startLoad", () => {
  it("keeps the last data while it loads again", async () => {
    const s = state();
    s.load("a", () => Promise.resolve("1"));
    await settled();
    expect(s.now()).toEqual({ key: "a", data: "1", error: null });

    const again = later<string>();
    s.load("a", () => again.promise);
    await settled();
    expect(s.now()?.data).toBe("1");
    again.resolve("2");
    await settled();
    expect(s.now()?.data).toBe("2");
  });

  it("does not count an answer that comes after it was cancelled", async () => {
    const s = state();
    const slow = later<string>();
    const cancel = s.load("a", () => slow.promise);
    cancel();
    s.load("b", () => Promise.resolve("new"));
    await settled();
    slow.resolve("old");
    await settled();
    expect(s.now()).toEqual({ key: "b", data: "new", error: null });

    const failing = later<string>();
    s.load("b", () => failing.promise)();
    failing.reject(new Error("late"));
    await settled();
    expect(s.now()?.error).toBeNull();
  });

  it("drops the data after an error, unless it is kept", async () => {
    const fail = () => Promise.reject(new Error("no server"));
    for (const [keep, key, data] of [
      [{}, "a", null],
      [{ overErrors: true }, "a", "1"],
      [{ overErrors: true }, "b", null],
      [{ overErrors: true, overKeys: true }, "b", "1"],
    ] as [Keep, string, string | null][]) {
      const s = state(keep);
      s.load("a", () => Promise.resolve("1"));
      await settled();
      s.load(key, fail);
      await settled();
      expect(s.now()).toEqual({ key, data, error: new Error("no server") });
      // The next answer clears the error.
      s.load(key, () => Promise.resolve("2"));
      await settled();
      expect(s.now()).toEqual({ key, data: "2", error: null });
    }
  });

  it("asks nothing when it is cancelled during the delay", () => {
    vi.useFakeTimers();
    try {
      const s = state();
      const load = vi.fn(() => Promise.resolve("1"));
      s.load("a", load, 150)();
      s.load("ab", load, 150);
      vi.advanceTimersByTime(149);
      expect(load).not.toHaveBeenCalled();
      vi.advanceTimersByTime(1);
      expect(load).toHaveBeenCalledTimes(1);
    } finally {
      vi.useRealTimers();
    }
  });
});

describe("reload", () => {
  it("changes the number of what depends on a source, once for several", () => {
    const before = [reloads(["tree", "saved"]), reloads(["runs"])];
    reload("tree");
    expect(reloads(["tree", "saved"])).not.toBe(before[0]);
    expect(reloads(["runs"])).toBe(before[1]);
  });
});

describe("shared", () => {
  let asked: ReturnType<typeof vi.fn<() => Promise<string>>>;
  beforeEach(() => void (asked = vi.fn(() => Promise.resolve("x"))));
  afterEach(() => vi.restoreAllMocks());

  it("asks once until a source is reloaded", async () => {
    const load = shared(asked, "catalog");
    await Promise.all([load(), load()]);
    await load();
    reload("runs");
    await load();
    expect(asked).toHaveBeenCalledTimes(1);
    reload("catalog");
    await load();
    expect(asked).toHaveBeenCalledTimes(2);
  });

  it("asks again after an error", async () => {
    asked.mockRejectedValueOnce(new Error("no server"));
    const load = shared(asked, "catalog");
    await expect(load()).rejects.toThrow("no server");
    await expect(load()).resolves.toBe("x");
  });

  it("keeps the new answer when an old request fails later", async () => {
    const old = later<string>();
    asked.mockReturnValueOnce(old.promise);
    const load = shared(asked, "catalog");
    const first = load();
    reload("catalog");
    await load();
    old.reject(new Error("late"));
    await expect(first).rejects.toThrow("late");
    await load();
    expect(asked).toHaveBeenCalledTimes(2);
  });
});
