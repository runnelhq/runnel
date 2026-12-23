import { describe, expect, it } from "vitest";
import type { Schema } from "./catalog";
import { fieldLines, insertField, missingIn, missingSecrets, placeholder, secretProblems, shortText, typeLabel, type SecretsInfo, type VariableInfo } from "./reference";

describe("secretProblems", () => {
  const info: SecretsInfo = {
    environments: ["dev", "prod"],
    secrets: [
      {
        name: "TOKEN",
        uses: [
          { file: "triggers/hooks.trigger.yaml", line: 5, column: 11 },
          { file: "triggers/hooks.trigger.yaml", line: 9, column: 11 },
          { file: "workflows/other.workflow.yaml", line: 3, column: 7 },
        ],
        environments: { dev: { store: "local", state: "missing" }, prod: { store: "local", state: "missing" } },
      },
      {
        name: "SET",
        uses: [{ file: "workflows/hooks.workflow.yaml", line: 4, column: 9 }],
        environments: { dev: { store: "local", state: "set" } },
      },
      {
        name: "FROM_ENV",
        uses: [{ file: "workflows/hooks.workflow.yaml", line: 6, column: 9 }],
        environments: { dev: { store: "env", state: "missing" } },
      },
    ],
  };
  const targets = new Map([
    ["triggers/hooks.trigger.yaml", "workflow:hooks"],
    ["triggers/nightly.trigger.yaml", "workflow:other"],
  ]);

  it("warns once per file that a run needs, at the first use", () => {
    expect(secretProblems(info, targets, "workflows/hooks.workflow.yaml")).toEqual([
      {
        file: "triggers/hooks.trigger.yaml",
        line: 5,
        column: 11,
        severity: "warning",
        message: "Secret TOKEN is not set in the local secret store of this project (dev, prod).",
        secret: { name: "TOKEN", env: "dev" },
      },
    ]);
  });

  it("warns about a connection that the run of the file reaches", () => {
    const uses = [{ file: "crm.connection.yaml", line: 8, column: 10, neededBy: ["a.workflow.yaml", "b.pipeline.yaml"] }];
    const crm: SecretsInfo = { environments: ["dev"], secrets: [{ name: "CRM", uses, environments: { dev: { store: "local", state: "missing" } } }] };
    const found = (path: string) => secretProblems(crm, new Map(), path).map((p) => `${p.file}:${p.line}`);
    expect(found("a.workflow.yaml")).toEqual(["crm.connection.yaml:8"]);
    expect(found("b.pipeline.yaml")).toEqual(["crm.connection.yaml:8"]);
    expect(found("c.workflow.yaml")).toEqual([]);
  });

  it("names no environment in a project without environments", () => {
    const one: SecretsInfo = {
      environments: [],
      secrets: [{ name: "KEY", uses: [{ file: "a.workflow.yaml", line: 1, column: 1 }], environments: { "": { store: "local", state: "missing" } } }],
    };
    expect(secretProblems(one, new Map(), "a.workflow.yaml").map((p) => [p.message, p.secret])).toEqual([
      ["Secret KEY is not set in the local secret store of this project.", { name: "KEY", env: "" }],
    ]);
  });

  it("is empty without secrets", () => {
    expect(secretProblems(null, targets, "workflows/hooks.workflow.yaml")).toEqual([]);
  });

  it("counts every missing value", () => {
    expect(missingSecrets(info)).toBe(3);
    expect(missingSecrets(null)).toBe(0);
  });
});

describe("missingIn", () => {
  const use = { file: "workflows/a.workflow.yaml", line: 4, column: 9 };
  const value = { value: "https://example.com", file: "project.yaml", line: 5 };
  const v = (over: Partial<VariableInfo>): VariableInfo => ({ name: "BASE", project: null, environments: {}, uses: [use], ...over });

  it("is true for a variable used without a value", () => {
    expect(missingIn(v({}), "dev")).toBe(true);
    expect(missingIn(v({ environments: { prod: value } }), "dev")).toBe(true);
  });

  it("is false with a value in project.yaml or the environment, or a default or parameter at each use", () => {
    expect(missingIn(v({ project: value }), "dev")).toBe(false);
    expect(missingIn(v({ environments: { dev: value } }), "dev")).toBe(false);
    expect(missingIn(v({ uses: [{ ...use, default: true }] }), "dev")).toBe(false);
    expect(missingIn(v({ uses: [{ ...use, parameter: true }] }), "dev")).toBe(false);
  });
});

describe("texts of fields", () => {
  it("leaves the trigger types out of a description", () => {
    expect(shortText("cron, interval: when to start; http: never")).toBe("When to start");
    expect(shortText("note: free text")).toBe("Note: free text");
    expect(shortText()).toBe("");
  });

  it.each([
    [{ enum: ["a"] }, "choice"],
    [{ type: "string", format: "runnel-duration" }, "duration"],
    [{ type: "boolean" }, "yes/no"],
    [{ type: "integer" }, "number"],
    [{ type: "array" }, "list"],
    [{ type: "object", properties: {} }, "object"],
    [{ type: "object" }, "map"],
    [{ type: "string" }, "text"],
    [{}, "value"],
  ] as [Schema, string][])("labels %j as %s", (s, label) => {
    expect(typeLabel(s)).toBe(label);
  });

  it.each([
    [{ type: "string" }, '""'],
    [{}, '""'],
    [{ type: "integer" }, ""],
    [{ type: "string", examples: ["https://example.com/a-b_c.json"] }, "https://example.com/a-b_c.json"],
    [{ type: "string", examples: ["0 6 * * 1-5"] }, '"0 6 * * 1-5"'],
    [{ type: "string", default: "yes" }, '"yes"'],
    [{ type: "integer", default: 3 }, "3"],
    [{ type: "string", enum: ["a: b"] }, '"a: b"'],
    [{ type: "string", enum: ["key:"] }, '"key:"'],
  ] as [Schema, string][])("writes %j as %s", (s, text) => {
    expect(placeholder(s)).toBe(text);
  });
});

describe("fieldLines", () => {
  it("finds the line of every key by its path", () => {
    const text = "kind: Trigger\r\nwith:\r\n  schedule: x\r\n  auth:\r\n    hmac:\r\n      header: X\r\n   odd: 1\r\nenabled: false\r\n";
    expect(Object.fromEntries(fieldLines(text))).toEqual({
      kind: 1,
      with: 2,
      "with.schedule": 3,
      "with.auth": 4,
      "with.auth.hmac": 5,
      "with.auth.hmac.header": 6,
      enabled: 8,
    });
  });
});

describe("insertField", () => {
  it("adds a top-level field at the end and selects its value", () => {
    const r = insertField("kind: Trigger\nenabled: false\n", "", "description", { type: "string" });
    expect(r.text).toBe('kind: Trigger\nenabled: false\ndescription: ""\n');
    expect([r.line, r.from, r.to]).toEqual([3, 14, 14]);
  });

  it("adds a field as the last entry of its block, before empty lines", () => {
    const r = insertField("with:\n  a: 1\n\nenabled: true\n", "with", "b", { type: "integer", default: 2 });
    expect(r.text).toBe("with:\n  a: 1\n  b: 2\n\nenabled: true\n");
    expect([r.line, r.from, r.to]).toEqual([3, 5, 6]);
  });

  it("creates a missing block and keeps CRLF", () => {
    const r = insertField("kind: Environment\r\n", "variables", "BASE", { type: "object" });
    expect(r.text).toBe("kind: Environment\r\nvariables:\r\n  BASE:\r\n    \r\n");
    expect([r.line, r.from, r.to]).toEqual([4, 4, 4]);
  });

  it("adds a field to a block written in one line", () => {
    const number: Schema = { type: "integer", default: 2 };
    const text = (t: string, parent: string, s = number) => {
      const r = insertField(t, parent, "b", s);
      return [r.text, r.text.split("\n")[r.line - 1].slice(r.from, r.to)];
    };
    expect(text("with: { a: 1 }\nx: 1\n", "with")).toEqual(["with: { a: 1, b: 2 }\nx: 1\n", "2"]);
    expect(text("with: {}  # none yet\n", "with")).toEqual(["with: { b: 2 }  # none yet\n", "2"]);
    expect(text("with:\n  auth: { type: basic, }\n", "with.auth", { type: "string" })).toEqual(['with:\n  auth: { type: basic, b: "" }\n', ""]);
    expect(text("with: { a: { c: 1 } }\n", "with", { type: "object" })).toEqual(["with: { a: { c: 1 }, b: {} }\n", ""]);
  });

  it("adds a field in a deeper block", () => {
    const text = "with:\n  auth:\n    hmac:\n      secret: x\n  path: /a\n";
    const r = insertField(text, "with.auth.hmac", "header", { type: "string", examples: ["X-Signature"] });
    expect(r.text).toBe("with:\n  auth:\n    hmac:\n      secret: x\n      header: X-Signature\n  path: /a\n");
    expect(r.line).toBe(5);
  });
});
