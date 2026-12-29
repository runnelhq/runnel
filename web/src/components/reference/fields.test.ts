import { describe, expect, it } from "vitest";
import type { Schema } from "../../catalog";
import { fieldGroups, type GroupInput } from "./fields";

const trigger: Schema = {
  properties: {
    type: { enum: ["cron", "http", "after"] },
    target: { description: "The workflow to run" },
    with: {
      required: ["schedule"],
      properties: { schedule: { description: "Cron expression" }, path: { description: "URL path" }, auth: {} },
      "x-runnel-variants": {
        cron: { properties: { schedule: {} } },
        http: { properties: { path: {}, auth: { properties: { hmac: { required: ["secret"], properties: { secret: {}, header: {} } } } } } },
        after: { properties: {} },
      },
    },
  },
  required: ["type"],
} as Schema;

const input = (over: Partial<GroupInput>): GroupInput => ({ schema: trigger, kind: "trigger", triggerType: "", connectionType: "", query: "", others: false, lines: new Map(), roots: [], ...over });
const names = (g: ReturnType<typeof fieldGroups>) => g.map((x) => [x.name, x.fields.map((f) => f.key), !!x.closed]);

describe("fieldGroups", () => {
  it("is empty without a schema", () => {
    expect(fieldGroups(input({ schema: null }))).toEqual([]);
  });
  it("splits the fields of a trigger by its type", () => {
    expect(names(fieldGroups(input({ triggerType: "cron" })))).toEqual([
      ["All triggers", ["type", "target"], false],
      ["with: for cron", ["schedule"], false],
      ["Other types: http, after", ["path", "auth"], true],
    ]);
    expect(fieldGroups(input({ triggerType: "cron" }))[1].fields[0]).toMatchObject({ parent: "with", required: true });
  });
  it("shows auth.hmac only when the file has it, and opens the other types with a query", () => {
    const g = fieldGroups(input({ triggerType: "http", lines: new Map([["with.auth.hmac", 4]]), query: "e" }));
    expect(names(g)).toEqual([
      ["All triggers", ["type", "target"], false],
      ["with: for http", [], false],
      ["auth.hmac", ["secret", "header"], false],
      ["Other types: cron, after", ["schedule"], false],
    ]);
    expect(g[2].fields[0]).toMatchObject({ parent: "with.auth.hmac", required: true });
  });
  it("offers trigger.run for an after trigger", () => {
    const roots = [{ name: "trigger", fields: [{ name: "run", fields: [{ name: "status", type: "string", description: "How it ended" }] }] }] as GroupInput["roots"];
    const g = fieldGroups(input({ triggerType: "after", roots }));
    expect(g[2]).toMatchObject({ name: "trigger.run in params", fields: [{ key: "status", parent: "trigger.run", exprType: "string" }] });
  });
  it("offers trigger.mail for a mail trigger", () => {
    const roots = [{ name: "trigger", fields: [{ name: "run", fields: [] }, { name: "mail", fields: [{ name: "id", type: "string", description: "Id" }] }] }] as GroupInput["roots"];
    const g = fieldGroups(input({ triggerType: "mail", roots }));
    expect(g[2]).toMatchObject({ name: "trigger.mail in params", note: "The new mail; nil with Run of the trigger", fields: [{ key: "id", parent: "trigger.mail" }] });
  });
  it("lists the fields of the type of a connection", () => {
    const connection = { properties: { type: {}, with: { "x-runnel-variants": { sqlite: { required: ["path"], properties: { path: {}, mode: {} } } } } } } as Schema;
    const g = fieldGroups(input({ schema: connection, kind: "connection", connectionType: "sqlite" }));
    expect(names(g)).toEqual([
      ["Connection", ["type"], false],
      ["with: for sqlite", ["path", "mode"], false],
    ]);
    expect(names(fieldGroups(input({ schema: connection, kind: "connection", connectionType: "smtp" })))).toEqual([["Connection", ["type", "with"], false]]);
  });
});
