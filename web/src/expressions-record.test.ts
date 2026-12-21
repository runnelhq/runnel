import { describe as group, expect, it } from "vitest";
import { describe, exprContext, extraRoots, suggest, tokens, withRecord, type ExprReference } from "./expressions";
import type { Workflow } from "./workflow";

// record in the editor (E33): its fields described with type and source, the name
// highlighted only where there is an incoming record.

const ref: ExprReference = {
  roots: [
    { name: "params", type: "map", description: "Parameters" },
    { name: "transform", type: "map", description: "Transform" },
  ],
  functions: [],
  variables: [],
};

const pipeline: Workflow = { name: "p", kind: "pipeline", actions: [] } as Workflow;
const plain = exprContext(ref, pipeline);
const fields = [
  { name: "amount", type: "decimal" },
  { name: "unit price", type: "string" },
  { name: "total", type: "calculated" },
];
const ctx = withRecord(plain, fields, ["read", "lookup"]);

group("describe record", () => {
  it("gives the type and the transforms the record comes from", () => {
    expect(describe("{{ record.amount * 2 }}", 10, ctx)).toEqual({ from: 3, to: 16, head: "record.amount: decimal", body: "Field of the incoming record · from read, lookup" });
    expect(describe(`{{ record["unit price"] }}`, 5, ctx)).toMatchObject({ head: `record["unit price"]: string` });
    expect(describe(`{{ record['unit price'] }}`, 5, ctx)).toMatchObject({ head: `record['unit price']: string` });
  });

  it("names a field calculated above in the list", () => {
    expect(describe("{{ record.total }}", 6, ctx)).toMatchObject({ head: "record.total", body: "Calculated above in this list" });
  });

  it("leaves out the source when it is not known", () => {
    expect(describe("{{ record.amount }}", 6, withRecord(plain, fields))?.body).toBe("Field of the incoming record");
  });

  it("describes nothing without a record, for unknown fields or outside an expression", () => {
    expect(describe("{{ record.amount }}", 6, plain)).toBeNull();
    expect(describe("{{ record.missing }}", 6, ctx)).toBeNull();
    expect(describe("record.amount", 3, ctx)).toBeNull();
    expect(describe("{{ my.record.amount }}", 9, ctx)).toBeNull();
  });
});

group("record as a name", () => {
  const roots = (text: string, extra: string[]) =>
    tokens(text, extra)
      .filter((t) => t.kind === "root")
      .map((t) => text.slice(t.from, t.to));

  it("is highlighted only where the context has a record", () => {
    expect(extraRoots(ctx)).toEqual(["record"]);
    expect(extraRoots(plain)).toEqual([]);
    expect(roots("{{ record.amount + params.x }}", extraRoots(ctx))).toEqual(["record", "params"]);
    expect(roots("{{ record.amount + params.x }}", extraRoots(plain))).toEqual(["params"]);
    expect(roots("{{ x.record }}", ["record"])).toEqual([]);
  });

  it("is offered only where the context has a record", () => {
    const labels = (c: typeof ctx) => suggest("{{ re", 5, c, true)?.options.map((o) => o.label) ?? [];
    expect(labels(ctx)).toContain("record");
    expect(labels(plain)).not.toContain("record");
  });
});
