import { describe, expect, it } from "vitest";
import type { Action, Problem, Workflow } from "../../workflow";
import { executionSummary, listEnvOf, problemsAt, scriptContext, withRaw } from "./actionFields";
import { isOncePerRun } from "../../rules";

const problem = (path: string, message = "bad"): Problem => ({ file: "w.yaml", severity: "error", path, message });

describe("problemsAt", () => {
  it("finds the problems of a field and remembers them as used", () => {
    const base = "$.actions[1]";
    const own = [
      problem(`${base}.timeout`),
      problem(`${base}.retry.attempts`),
      problem(`${base}.with`, 'field "url" is required'),
      problem(`${base}.with`, "parse error (code): script, line 2: x"),
      problem(`${base}.with.items[0]`),
      problem(`${base}.timeoutX`),
    ];
    const { at, used } = problemsAt(own, base);
    expect(at("timeout")).toEqual([own[0]]);
    expect(at("retry")).toEqual([own[1]]);
    expect(at("with.url", "url")).toEqual([own[2]]);
    expect(at("with.script", "script")).toEqual([own[3]]);
    expect(at("with.items")).toEqual([own[4]]);
    expect(own.filter((p) => !used.has(p))).toEqual([own[5]]);
  });
});

describe("listEnvOf", () => {
  it("takes sources and targets from the links that are not disabled", () => {
    const workflow: Workflow = {
      name: "p",
      links: [
        { from: "a", to: "t" },
        { from: "a", to: "t" },
        { from: "b", to: "t", type: "info" },
        { from: "c", to: "t", disabled: true },
        { from: "t", to: "x" },
        { from: "t", to: "y", type: "error" },
        { from: "t", to: "z", disabled: true },
      ],
    };
    const action: Action = { id: "t", type: "core.calculate" };
    const env = listEnvOf(workflow, action, { t: { input: { fields: [{ name: "f" }] }, info: { fields: [{ name: "g" }] } } } as never);
    expect(env).toEqual({ fields: [{ name: "f" }], sequential: "record", infoFields: [{ name: "g" }], sources: ["a"], targets: ["x"] });
    expect(listEnvOf({ name: "w" }, { id: "t", type: "core.log" })).toEqual({ fields: null, sequential: undefined, infoFields: null, sources: [], targets: [] });
    expect(listEnvOf({ name: "w" }, { id: "t", type: "core.set" }).sequential).toBe("values");
  });
});

describe("scriptContext", () => {
  const action: Action = { id: "s", type: "core.script", with: { params: { a: 1, b: 2 } } };
  it("offers the record only for the script of a transform", () => {
    expect(scriptContext(action, true, "script", null)).toEqual({ record: true, fields: null, params: ["a", "b"] });
    expect(scriptContext(action, true, "init", null)?.record).toBe(false);
    expect(scriptContext(action, false, "script", null)?.record).toBe(false);
  });
  it("is not for files or other types", () => {
    expect(scriptContext(action, true, "file", null)).toBeUndefined();
    expect(scriptContext({ id: "l", type: "core.log" }, false, "script", null)).toBeUndefined();
    expect(scriptContext({ id: "s", type: "core.script", with: { params: ["x"] } }, false, "script", null)?.params).toEqual([]);
  });
});

describe("executionSummary", () => {
  it("lists what differs from the defaults", () => {
    expect(executionSummary({ id: "a", type: "core.log" }, false)).toBe("");
    expect(executionSummary({ id: "a", type: "core.log", timeout: "5m", retry: { attempts: 3 }, continueOnError: true, join: "first" }, false)).toBe(
      "timeout · retry 3× · continue on error · join first",
    );
    expect(executionSummary({ id: "a", type: "core.log", retry: { attempts: 1 }, join: "odd" }, false)).toBe("join odd");
    expect(executionSummary({ id: "a", type: "core.filter" }, true)).toBe("copies 1 · copy");
    expect(executionSummary({ id: "a", type: "core.filter", copies: 4, distribution: "round-robin", maxErrors: "10" }, true)).toBe(
      "copies 4 · round-robin · max errors 10",
    );
  });
});

describe("withRaw", () => {
  it("keeps a value the choices do not know", () => {
    const options: [string, string][] = [["a", "A"]];
    expect(withRaw(options, "a")).toBe(options);
    expect(withRaw(options, undefined)).toBe(options);
    expect(withRaw(options, "x")).toEqual([["a", "A"], ["x", "x"]]);
  });
});

describe("isOncePerRun", () => {
  it("knows the fields evaluated once per run (S79)", () => {
    for (const t of ["csv.output", "excel.output", "json.output", "xml.output"]) expect(isOncePerRun(t, "path")).toBe(true);
    expect(isOncePerRun("core.constant", "fields")).toBe(true);
    expect(isOncePerRun("csv.output", "fields")).toBe(false);
    expect(isOncePerRun("core.filter", "condition")).toBe(false);
    expect(isOncePerRun("csv.input", "path")).toBe(false);
  });
});
