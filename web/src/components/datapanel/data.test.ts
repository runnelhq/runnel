import { describe, expect, it } from "vitest";
import type { LogLine } from "../../runtypes";
import { cutText, entriesSummary, findTable, notRunEntries, preview, ranges, stepLines } from "./data";

describe("ranges", () => {
  it("joins runs of numbers", () => {
    expect(ranges([])).toBe("");
    expect(ranges([4])).toBe("4");
    expect(ranges([3, 5, 6])).toBe("3, 5–6");
    expect(ranges([8, 9, 10, 11, 12])).toBe("8–12");
  });
});

describe("findTable", () => {
  it("takes a list of objects with the columns of all of them", () => {
    const t = findTable([{ a: 1 }, { a: 2, b: "x" }]);
    expect(t?.rel).toBe("");
    expect(t?.columns).toEqual([
      ["a", "integer"],
      ["b", "string"],
    ]);
  });

  it("takes the first part that is a list of objects", () => {
    const t = findTable({ count: 2, items: [{ id: 1 }], other: [{ x: 1 }] });
    expect(t?.rel).toBe("items");
    expect(t?.list).toHaveLength(1);
  });

  it("writes a key that is no name in brackets", () => {
    expect(findTable({ "": [{ a: 1 }] })?.rel).toBe('[""]');
    expect(findTable({ "the rows": [{ a: 1 }] })?.rel).toBe('["the rows"]');
  });

  it("prefers a type over null for a column", () => {
    expect(findTable([{ a: null }, { a: true }])?.columns).toEqual([["a", "boolean"]]);
  });

  it("finds nothing in other values", () => {
    expect(findTable([])).toBeNull();
    expect(findTable([1, 2])).toBeNull();
    expect(findTable({ a: 1 })).toBeNull();
    expect(findTable("text")).toBeNull();
  });
});

describe("preview", () => {
  it("shows the first key of an object", () => {
    expect(preview({ id: 7, name: "x" })).toBe("{ id: 7, … }");
    expect(preview({ inner: { a: 1 } })).toBe("{ inner: …, … }");
    expect(preview({})).toBe("{ }");
    expect(preview("x")).toBe('"x"');
    expect(preview(null)).toBe("null");
  });
});

describe("cutText", () => {
  it("names what was kept", () => {
    expect(cutText({ part: "output", path: "", kind: "list", kept: 1000, length: 1 })).toBe("the first 1,000 of 1 entry");
    expect(cutText({ part: "output", path: "", kind: "object", kept: 2, length: 5 })).toBe("the first 2 of 5 keys");
    expect(cutText({ part: "input", path: "", kind: "text", kept: 10, length: 2048 })).toBe("the first 10 of 2,048 bytes");
  });
});

describe("entries", () => {
  const entries = [
    { index: 1, status: "succeeded" },
    { index: 2, status: "failed" },
    { index: 3, status: "skipped" },
    { index: 4, status: "cancelled" },
  ];

  it("lists those that did not run", () => {
    expect(notRunEntries(entries)).toEqual([3, 4]);
  });

  it("sums them up", () => {
    expect(entriesSummary(entries)).toBe("1 succeeded · 1 failed · 2 not run");
    expect(entriesSummary([{ index: 1, status: "succeeded" }])).toBe("1 succeeded");
  });
});

describe("stepLines", () => {
  const line = (actionId: string | undefined, message: string): LogLine => ({ time: "", level: "info", actionId, message });
  const log = [line("a", "[1/2] one"), line("a", "[2/2] two"), line("a", "done"), line("b", "[1/2] other"), line(undefined, "run")];

  it("keeps the lines of the step", () => {
    expect(stepLines(log, "a").map((l) => l.message)).toEqual(["[1/2] one", "[2/2] two", "done"]);
  });

  it("keeps those of an entry and those of no entry", () => {
    expect(stepLines(log, "a", 2).map((l) => l.message)).toEqual(["[2/2] two", "done"]);
  });
});
