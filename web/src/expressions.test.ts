import { describe as group, expect, it } from "vitest";
import { describe, exprContext, setValues, suggest, withValues, type ExprReference } from "./expressions";
import type { Workflow } from "./workflow";

// The values of core.set in the editor (S133b): values.<name> in a value, results.<id>.output.<name>
// elsewhere, and their type when pointing at them.

const ref: ExprReference = {
  roots: [
    { name: "params", type: "map", description: "Parameters" },
    { name: "results", type: "map", description: "Results", fields: [{ name: "output", type: "map", description: "Output" }] },
    { name: "values", type: "map", description: "Values above" },
    { name: "transform", type: "map", description: "Transform" },
  ],
  functions: [],
  variables: [],
};

const workflow: Workflow = {
  name: "w",
  actions: [
    {
      id: "period",
      type: "core.set",
      with: {
        values: [
          { name: "from", type: "date", description: "First day", value: "{{ today() }}" },
          { name: "file", value: "out.xlsx" },
          { value: "no name" },
        ],
      },
    },
    { id: "each", type: "core.set", forEach: "{{ [1, 2] }}", with: { values: [{ name: "n", type: "int", value: "{{ row }}" }] } },
    { id: "log", type: "core.log", with: { message: "x" } },
    { id: "state", type: "core.get-state", with: { values: [{ name: "since", key: "orders.changed", type: "datetime" }, { name: "etag", key: "orders.etag" }] } },
    { id: "single", type: "core.get-state", with: { key: "a" } },
  ],
};

const names = (s: ReturnType<typeof suggest>) => s?.options.map((o) => `${o.label}:${o.detail ?? ""}`);

group("setValues", () => {
  it("lists the named values with their type, string by default", () => {
    expect(setValues(workflow.actions![0])).toEqual([
      { name: "from", type: "date", description: "First day" },
      { name: "file", type: "string", description: undefined },
    ]);
    expect(setValues({ id: "x", type: "core.set", with: { values: "{{ x }}" } })).toEqual([]);
  });
});

group("exprContext", () => {
  it("knows the values of core.set without forEach and leaves out the root values", () => {
    const ctx = exprContext(ref, workflow);
    expect(Object.keys(ctx.sets ?? {})).toEqual(["period"]);
    expect(ctx.ref.roots.map((r) => r.name)).toEqual(["params", "results"]);
  });

  it("knows them in a composite action too", () => {
    const ctx = exprContext(ref, workflow, { name: "c", fieldNames: [] } as never);
    expect(ctx.sets?.period?.map((v) => v.name)).toEqual(["from", "file"]);
  });
});

group("suggest", () => {
  const ctx = exprContext(ref, workflow);

  it("suggests the values of a core.set after output.", () => {
    const text = "{{ results.period.output.";
    expect(names(suggest(text, text.length, ctx))).toEqual(["from:date", "file:string"]);
  });

  it("suggests the values of a core.get-state with values", () => {
    const at = (text: string) => names(suggest(text, text.length, ctx));
    expect(at("{{ results.state.output.")).toEqual(["values:map", "found:map", "updated:map"]);
    expect(at("{{ results.state.output.values.")).toEqual(["since:datetime", "etag:string"]);
    expect(at("{{ results.state.output.found.")).toEqual(["since:bool", "etag:bool"]);
    expect(at("{{ results.state.output.other.")).toBeUndefined();
    expect(at("{{ results.single.output.")).toBeUndefined();
  });

  it("suggests nothing after output. of other actions or with forEach", () => {
    for (const text of ["{{ results.log.output.", "{{ results.each.output.", "{{ results.nothing.output."]) {
      expect(suggest(text, text.length, ctx)).toBeNull();
    }
  });

  it("suggests only the values above in a value of core.set", () => {
    const text = "{{ values.";
    expect(suggest(text, text.length, ctx)).toBeNull(); // no root values outside of core.set
    const inSet = withValues(ctx, [{ name: "from", type: "date", description: "First day" }]);
    expect(inSet.ref.roots.map((r) => r.name)).toContain("values");
    expect(names(suggest(text, text.length, inSet))).toEqual(["from:date"]);
    expect(suggest(text, text.length, inSet)?.options[0].info).toBe("First day");
    // values is a name of the context.
    expect(suggest("{{ ", 3, inSet)?.options.map((o) => o.label)).toContain("values");
  });

  it("does not add the root twice", () => {
    const twice = withValues(withValues(ctx, []), [{ name: "a" }]);
    expect(twice.ref.roots.filter((r) => r.name === "values")).toHaveLength(1);
    expect(names(suggest("{{ values.", 10, twice))).toEqual(["a:string"]);
  });
});

group("describe", () => {
  const ctx = withValues(exprContext(ref, workflow), [{ name: "from", type: "date", description: "First day" }, { name: "month", type: "date" }]);

  it("shows the type and description of a value above", () => {
    const text = "{{ addDays(values.from, 30) }}";
    const info = describe(text, text.indexOf("from"), ctx);
    expect(info).toEqual({ from: 11, to: 22, head: "values.from: date", body: "Value set above · First day" });
    expect(describe("{{ values.month }}", 5, ctx)?.body).toBe("Value set above");
  });

  it("shows the type of a value of a core.set", () => {
    const text = "Report {{ results.period.output.file }}";
    expect(describe(text, text.indexOf("file"), ctx)).toMatchObject({ head: "results.period.output.file: string", body: "Value of period (core.set)" });
  });

  it("shows the values of a core.get-state", () => {
    const at = (text: string, word: string) => describe(text, text.indexOf(word), ctx);
    expect(at("{{ results.state.output.values.since }}", "since")).toMatchObject({ head: "results.state.output.values.since: datetime", from: 3, to: 36 });
    expect(at("{{ results.state.output.found.etag }}", "etag")?.head).toBe("results.state.output.found.etag: bool");
    expect(at("{{ results.state.output.values.none }}", "none")).toBeNull();
    // A part of a value of core.set shows the value.
    expect(at("{{ results.period.output.file.x }}", "file")).toMatchObject({ head: "results.period.output.file: string", to: 29 });
  });

  it("shows nothing for unknown names, other texts or outside of expressions", () => {
    expect(describe("{{ values.until }}", 5, ctx)).toBeNull();
    expect(describe("{{ results.log.output.x }}", 5, ctx)).toBeNull();
    expect(describe("values.from", 3, ctx)).toBeNull();
    expect(describe("{{ my.values.from }}", 9, ctx)).toBeNull();
    expect(describe("{{ values.from }}", 0, ctx)).toBeNull();
  });
});

group("keys of the state", () => {
  const ctx = { ...exprContext(ref, workflow), keys: [{ name: "orders.changed", text: "set by 1" }, { name: "prices.etag", warning: "⚠ set by 2", text: "read by 1" }] };
  it("are offered for the whole text, but not beside an expression", () => {
    expect(suggest("orders.ch", 9, ctx)).toMatchObject({ from: 0, options: [{ apply: "orders.changed", detail: "set by 1" }, { warning: "⚠ set by 2", detail: "· read by 1" }] });
    expect(suggest("load.{{ row }}", 3, ctx)).toBeNull();
    expect(suggest("orders", 6, exprContext(ref, workflow))).toBeNull();
  });
});
