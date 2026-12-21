import { describe, expect, it } from "vitest";
import { callerFields, countsArrow, executorOutput, mappedFile, mappedName, mappingParts, mappingRunDetail, outgoingOrigins, outputEdit, ownSection, renamesOf } from "./mapping";
import type { RunDetail } from "./runs";
import type { Action, Workflow } from "./workflow";

const mapping = (pipeline: unknown): Action => ({ id: "m", type: "core.run-pipeline", with: { pipeline } }) as Action;

describe("mappedName", () => {
  it("is the fixed name of the pipeline", () => {
    expect(mappedName(mapping("clean-city"))).toBe("clean-city");
  });
  it("is null without a fixed name or for another type", () => {
    expect(mappedName(mapping(""))).toBeNull();
    expect(mappedName(mapping("${name}"))).toBeNull();
    expect(mappedName(mapping("{{ params.p }}"))).toBeNull();
    expect(mappedName(mapping(3))).toBeNull();
    expect(mappedName({ id: "c", type: "core.calculate", with: { pipeline: "clean-city" } } as Action)).toBeNull();
    expect(mappedName(undefined)).toBeNull();
  });
  it("is the pipeline of an executor as well", () => {
    expect(mappedName({ id: "e", type: "core.pipeline-executor", with: { pipeline: "letter" } } as Action)).toBe("letter");
  });
});

describe("executor", () => {
  const executor = (rows?: string): Action => ({ id: "each", type: "core.pipeline-executor", with: { pipeline: "letter", ...(rows ? { rows } : {}) } }) as Action;
  const workflow = (rows?: string): Workflow =>
    ({
      kind: "pipeline",
      actions: [executor(rows), { id: "sent", type: "core.log" }, { id: "done", type: "core.dummy" }, { id: "failed", type: "core.log" }],
      links: [
        { from: "each", to: "sent" },
        { from: "each", to: "done" },
        { from: "each", to: "failed", type: "error" },
      ],
    }) as Workflow;

  it("names the output of each link: rows for its target, main for the others", () => {
    expect(executorOutput(executor("sent"), "sent")).toBe("rows");
    expect(executorOutput(executor("sent"), "done")).toBe("main");
    expect(executorOutput(executor(), "sent")).toBe("main");
    expect(executorOutput(mapping("letter"), "sent")).toBeNull();
    expect(executorOutput(undefined, "sent")).toBeNull();
  });
  it("sets rows on choosing it, removes it on choosing main, and makes an error link a data link", () => {
    expect(outputEdit(workflow(), 0, "rows")).toEqual({ set: [{ id: "each", field: "with.rows", value: "sent" }], updateLinks: [] });
    expect(outputEdit(workflow("sent"), 1, "rows")).toEqual({ set: [{ id: "each", field: "with.rows", value: "done" }], updateLinks: [] });
    expect(outputEdit(workflow("sent"), 0, "main")).toEqual({ set: [{ id: "each", field: "with.rows", value: null }], updateLinks: [] });
    expect(outputEdit(workflow("sent"), 2, "main")).toEqual({ set: [], updateLinks: [{ index: 2, type: "data" }] });
    expect(outputEdit(workflow("sent"), 2, "rows")).toEqual({ set: [{ id: "each", field: "with.rows", value: "failed" }], updateLinks: [{ index: 2, type: "data" }] });
  });
  it("moves an output: results on the link of rows makes rows free", () => {
    const w = workflow("sent");
    w.actions![0].with!.results = "done";
    expect(executorOutput(w.actions![0], "done")).toBe("results");
    expect(outputEdit(w, 0, "results")).toEqual({
      set: [
        { id: "each", field: "with.rows", value: null },
        { id: "each", field: "with.results", value: "sent" },
      ],
      updateLinks: [],
    });
    expect(outputEdit(w, 1, "main")).toEqual({ set: [{ id: "each", field: "with.results", value: null }], updateLinks: [] });
  });
  it("changes nothing that is already so, or on a link of another transform", () => {
    expect(outputEdit(workflow("sent"), 0, "rows")).toBeNull();
    expect(outputEdit(workflow("sent"), 1, "main")).toBeNull();
    expect(outputEdit(workflow(), 9, "rows")).toBeNull();
    expect(outputEdit({ kind: "pipeline", actions: [mapping("x"), { id: "b", type: "core.log" }], links: [{ from: "m", to: "b" }] } as Workflow, 0, "rows")).toBeNull();
  });
  it("shows renames, outputs and the fields of other kinds of groups in sections of their own or not at all", () => {
    const ex = (groupBy?: string): Action => ({ id: "e", type: "core.pipeline-executor", with: groupBy ? { groupBy } : {} }) as Action;
    expect(ownSection(ex(), true, "rows")).toBe(true);
    expect(ownSection(ex(), true, "results")).toBe(true);
    expect(ownSection(ex(), true, "input")).toBe(true);
    expect(ownSection(ex(), true, "params")).toBe(false);
    expect(ownSection(ex(), true, "groupBy")).toBe(false);
    expect(ownSection(ex(), true, "groupSize")).toBe(true);
    expect(ownSection(ex("size"), true, "groupSize")).toBe(false);
    expect(ownSection(ex("size"), true, "groupField")).toBe(true);
    expect(ownSection(ex("field"), true, "groupField")).toBe(false);
    expect(ownSection(mapping("x"), true, "rows")).toBe(false);
    expect(ownSection(mapping("x"), true, "output")).toBe(true);
    expect(ownSection({ id: "s", type: "core.switch" } as Action, true, "input")).toBe(false);
    expect(ownSection(ex(), false, "rows")).toBe(false);
    expect(mappingParts(true, "core.pipeline-executor")).toEqual({ mapping: false, runs: true, fromResult: false });
  });
  it("gives a workflow executor the outputs results and outputs instead of rows (S25e2)", () => {
    const wx = (w: Record<string, unknown>): Action => ({ id: "each", type: "core.workflow-executor", with: { workflow: "check", ...w } }) as Action;
    expect(executorOutput(wx({ outputs: "sent", results: "runs" }), "sent")).toBe("outputs");
    expect(executorOutput(wx({ outputs: "sent", results: "runs" }), "runs")).toBe("results");
    expect(executorOutput(wx({ rows: "sent" }), "sent")).toBe("main");
    const w = workflow();
    w.actions![0] = wx({ outputs: "sent" });
    expect(outputEdit(w, 1, "outputs")).toEqual({ set: [{ id: "each", field: "with.outputs", value: "done" }], updateLinks: [] });
    expect(outputEdit(w, 0, "results")).toEqual({
      set: [
        { id: "each", field: "with.outputs", value: null },
        { id: "each", field: "with.results", value: "sent" },
      ],
      updateLinks: [],
    });
    expect(ownSection(wx({}), true, "outputs")).toBe(true);
    expect(ownSection(wx({}), true, "results")).toBe(true);
    expect(ownSection(wx({}), true, "groupSize")).toBe(true);
    expect(ownSection(wx({}), true, "workflow")).toBe(false);
    expect(ownSection(wx({}), true, "input")).toBe(false);
    expect(mappingParts(true, "core.workflow-executor")).toEqual({ mapping: false, runs: true, fromResult: false });
    expect(mappedName(wx({}))).toBe("check");
    expect(mappedFile(wx({}), ["pipelines/check.pipeline.yaml", "workflows/check.workflow.yaml"])).toBe("workflows/check.workflow.yaml");
  });
});

describe("mappedFile", () => {
  const files = ["pipelines/clean-city.pipeline.yaml", "workflows/clean-city.workflow.yaml", "pipelines/other.pipeline.yaml"];
  it("finds the pipeline by its name", () => {
    expect(mappedFile(mapping("clean-city"), files)).toBe("pipelines/clean-city.pipeline.yaml");
  });
  it("is null for a pipeline that is not found", () => {
    expect(mappedFile(mapping("missing"), files)).toBeNull();
  });
});

describe("renamesOf", () => {
  it("keeps the complete entries", () => {
    expect(renamesOf([{ name: "ort", as: "city" }, { name: "x" }, null, "y"])).toEqual([{ name: "ort", as: "city" }]);
    expect(renamesOf(undefined)).toEqual([]);
  });
});

describe("outgoingOrigins", () => {
  it("names renamed and added fields, not those passed through", () => {
    const notes = outgoingOrigins(
      { fields: [{ name: "kdnr" }, { name: "ort" }, { name: "hasCity" }, { name: "country" }] },
      { fields: [{ name: "kdnr" }, { name: "ort" }] },
      [{ name: "valid", as: "hasCity" }],
      "clean-city",
    );
    expect([...notes]).toEqual([
      ["hasCity", "valid of clean-city"],
      ["country", "from clean-city"],
    ]);
  });
});

describe("mappingRunDetail", () => {
  const line = (actionId: string | undefined, message: string, level: "debug" | "info" = "debug") => ({ time: "2026-12-21T06:13:17.286Z", level, actionId, message });
  const outer: RunDetail = {
    id: "OUTER",
    path: "pipelines/customers-city.pipeline.yaml",
    kind: "pipeline",
    name: "customers-city",
    environment: "dev",
    status: "succeeded",
    startedAt: "2026-12-21T06:13:17.280Z",
    durationMs: 2,
    actions: [
      { id: "read", type: "csv.input", status: "succeeded", runs: 1, counts: { read: 0, written: 4 } },
      {
        id: "city",
        type: "core.run-pipeline",
        status: "succeeded",
        runs: 1,
        counts: { read: 4, written: 4 },
        mapping: {
          pipeline: "clean-city",
          runId: "INNER",
          status: "succeeded",
          durationMs: 1,
          linkRows: [4, 4],
          transforms: [
            { id: "in", type: "core.from-result", status: "succeeded", durationMs: 0, counts: { read: 0, written: 4 } },
            { id: "clean", type: "core.calculate", status: "succeeded", durationMs: 0, counts: { read: 4, written: 4 } },
          ],
        },
      },
    ],
    log: [
      line("read", "read 4 rows from data/customers.csv", "info"),
      line("city", 'pipeline "clean-city" started, run INNER'),
      line("city", "clean-city/in: read 0, written 4 in 0s"),
      line("city", "clean-city/clean: read 4, written 4 in 0s"),
      line("city", 'pipeline "clean-city" succeeded in 1ms', "info"),
      line("city", "read 4, written 4 in 2ms", "info"),
    ],
  };

  it("is the run of the pipeline with the lines of its log under the ids of its transforms", () => {
    const d = mappingRunDetail(outer, "city")!;
    expect(d.id).toBe("INNER");
    expect(d.name).toBe("clean-city");
    expect(d.environment).toBe("dev");
    expect(d.linkRows).toEqual([4, 4]);
    expect(d.actions.map((a) => [a.id, a.status, a.counts?.written])).toEqual([
      ["in", "succeeded", 4],
      ["clean", "succeeded", 4],
    ]);
    expect(d.log.map((l) => [l.actionId, l.message])).toEqual([
      [undefined, 'pipeline "clean-city" started, run INNER'],
      ["in", "read 0, written 4 in 0s"],
      ["clean", "read 4, written 4 in 0s"],
      [undefined, 'pipeline "clean-city" succeeded in 1ms'],
    ]);
  });

  it("is null for a transform without a run of a pipeline", () => {
    expect(mappingRunDetail(outer, "read")).toBeNull();
    expect(mappingRunDetail(outer, "nope")).toBeNull();
  });
});

describe("countsArrow", () => {
  it("leaves out read for a transform that read nothing", () => {
    expect(countsArrow({ read: 0, written: 4 })).toBe("4");
    expect(countsArrow({ read: 4, written: 3 })).toBe("4 → 3");
  });
});

describe("callerFields", () => {
  const caller = (fields: unknown, input: { name: string; as: string }[] = []) =>
    ({ path: "pipelines/customers-city.pipeline.yaml", name: "customers-city", transform: "city", fields, input }) as Parameters<typeof callerFields>[0];
  it("puts the names of input in place of the fields and notes their name at the caller", () => {
    const got = callerFields(
      caller(
        {
          fields: [
            { name: "kdnr", type: "int" },
            { name: "ort", type: "string" },
            { name: "name", type: "string" },
          ],
        },
        [{ name: "ort", as: "city" }],
      ),
    );
    expect(got?.schema.fields).toEqual([
      { name: "kdnr", type: "int" },
      { name: "city", type: "string" },
      { name: "name", type: "string" },
    ]);
    expect([...got!.notes]).toEqual([["city", "ort, renamed"]]);
  });
  it("drops a field that a rename replaces, and adds a renamed field an open schema may bring", () => {
    const got = callerFields(
      caller(
        { fields: [{ name: "city", type: "string" }, { name: "ort", type: "string" }], open: true },
        [
          { name: "ort", as: "city" },
          { name: "plz", as: "zip" },
        ],
      ),
    );
    expect(got?.schema).toEqual({ fields: [{ name: "city", type: "string" }, { name: "zip" }], open: true });
    expect(got?.notes.get("zip")).toBe("plz, renamed");
  });
  it("is null when the fields of the caller are not known", () => {
    expect(callerFields(caller(undefined))).toBeNull();
  });
});
