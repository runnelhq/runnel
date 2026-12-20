import { describe, expect, it } from "vitest";
import type { Problem } from "../../workflow";
import { fieldKind, fieldLabel, numberValue, placeholderOf, splitProblems } from "./schemaField";

describe("fieldLabel", () => {
  it("splits camel case into words", () => {
    expect(fieldLabel("maxRecords")).toBe("Max records");
    expect(fieldLabel("url")).toBe("Url");
  });
});

describe("splitProblems", () => {
  it("assigns problems of an entry to it and keeps the rest for the list", () => {
    const problems: Problem[] = [
      { file: "w.yaml", message: "bad", severity: "error", path: "$.steps[0].with.fields[2].name" },
      { file: "w.yaml", message: "careful", severity: "warning", path: "$.steps[0].with.fields[0]" },
      { file: "w.yaml", message: "list", severity: "error", path: "$.steps[0].with.fields" },
      { file: "w.yaml", message: "other", severity: "error", path: "$.steps[0].with.fieldsX[1]" },
    ];
    const { entryProblems, listProblems } = splitProblems(problems, "fields");
    expect(entryProblems).toEqual([
      { index: 2, message: "bad", warning: false },
      { index: 0, message: "careful", warning: true },
    ]);
    expect(listProblems.map((p) => p.message)).toEqual(["list", "other"]);
  });
});

describe("placeholderOf", () => {
  it("prefers the default over an example", () => {
    expect(placeholderOf({ default: 5, examples: [7] })).toBe("5 (default)");
    expect(placeholderOf({ examples: ["a.csv"] })).toBe("e.g. a.csv");
    expect(placeholderOf({})).toBeUndefined();
  });
});

describe("numberValue", () => {
  it("reads numbers and keeps variables and expressions", () => {
    expect(numberValue("", true)).toEqual({ value: null });
    expect(numberValue("42", true)).toEqual({ value: 42 });
    expect(numberValue("1.5", false)).toEqual({ value: 1.5 });
    expect(numberValue("${env:N}", true)).toEqual({ value: "${env:N}" });
    expect(numberValue("{{ params.n }}", true)).toEqual({ value: "{{ params.n }}" });
  });
  it("rejects what is not a number", () => {
    expect(numberValue("1.5", true)).toEqual({ error: "Enter a whole number" });
    expect(numberValue("abc", false)).toEqual({ error: "Enter a number" });
    expect(numberValue(" ", false)).toEqual({ error: "Enter a number" });
  });
});

describe("fieldKind", () => {
  const all = { map: true, list: true, script: true, sources: true };
  const none = { map: false, list: false, script: false, sources: false };
  it("shows mappings and lists only when the panel can change them", () => {
    expect(fieldKind({ type: "object" }, { a: "1" }, all)).toBe("map");
    expect(fieldKind({ type: "object" }, { a: "1" }, none)).toBe("yaml");
    expect(fieldKind({ type: "object", properties: {} }, undefined, all)).toBe("yaml");
    expect(fieldKind({ type: "array" }, ["a"], all)).toBe("list");
    expect(fieldKind({ type: "array" }, null, none)).toBe("yaml");
    expect(fieldKind({ type: "array" }, "text", all)).toBe("yaml");
    expect(fieldKind({ type: "string" }, { nested: true }, all)).toBe("yaml");
  });
  it("picks the input of a scalar from type and format", () => {
    expect(fieldKind({ type: "boolean" }, true, all)).toBe("boolean");
    expect(fieldKind({ type: "string", format: "runnel-source" }, "a", all)).toBe("source");
    expect(fieldKind({ type: "string", format: "runnel-source" }, "a", none)).toBe("text");
    expect(fieldKind({ type: "string", format: "runnel-secret" }, "TOKEN", all)).toBe("secret");
    expect(fieldKind({ type: "string", format: "runnel-connection" }, "db", all)).toBe("connection");
    expect(fieldKind({ type: "string", format: "runnel-connection" }, "${env:DB}", all)).toBe("text");
    expect(fieldKind({ type: "string", format: "runnel-connection" }, "{{ params.db }}", all)).toBe("text");
    expect(fieldKind({ type: "string", enum: ["a", "b"] }, "a", all)).toBe("enum");
    expect(fieldKind({ type: "string", format: "runnel-script" }, "x()", all)).toBe("script");
    expect(fieldKind({ type: "string", format: "runnel-script" }, "x()", none)).toBe("text");
    expect(fieldKind({ type: "integer" }, 3, all)).toBe("number");
    expect(fieldKind({ type: "number" }, undefined, all)).toBe("number");
    expect(fieldKind({ type: "string" }, undefined, all)).toBe("text");
  });
});
