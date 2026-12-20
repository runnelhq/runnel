import { describe, expect, it } from "vitest";
import type { TryResult } from "../../tryit";
import { keptText, lineOfError, missingKey, typeText, valueNotes } from "./text";

const result = (r: Partial<TryResult>): TryResult => ({ keepsType: true, ...r });

describe("typeText", () => {
  it("gives the size of texts, lists and objects", () => {
    expect(typeText(result({ type: "text", size: 1 }))).toBe("1 character");
    expect(typeText(result({ type: "list", size: 3 }))).toBe("3 entries");
    expect(typeText(result({ type: "object", size: 2 }))).toBe("2 keys");
    expect(typeText(result({ type: "integer" }))).toBe("");
  });
});

describe("valueNotes", () => {
  it("tells what a link would do", () => {
    expect(valueNotes(result({ type: "boolean", value: true }), true)).toBe("the link would be followed");
    expect(valueNotes(result({ type: "boolean", value: false }), true)).toBe("the link would not be followed");
    expect(valueNotes(result({ type: "text", size: 2, keepsType: false }), true)).toBe("2 characters · a condition must give true or false");
  });

  it("tells why a result is a text", () => {
    expect(valueNotes(result({ type: "text", size: 3, keepsType: false }), false)).toBe("3 characters · text around {{ }} makes the result a text");
    expect(valueNotes(result({ type: "text", size: 3 }), false)).toBe("3 characters");
    expect(valueNotes(result({}), false)).toBe("");
  });
});

describe("missingKey", () => {
  it("takes the last name of the empty path", () => {
    expect(missingKey({ kind: "runtime", message: "", line: 1, column: 1, empty: "results.a.output.nme", keys: ["name"] })).toBe("nme");
    expect(missingKey({ kind: "runtime", message: "", line: 1, column: 1, empty: "x" })).toBeNull();
  });
});

describe("keptText", () => {
  it("takes the part kept from the warning of the path", () => {
    const warnings = [{ kind: "truncated" as const, path: "results.a.output", message: "cut (3 of 10 kept)" }];
    expect(keptText(warnings, "results.a.output")).toBe("(3 of 10 kept)");
    expect(keptText(warnings, "results.b")).toBe("");
    expect(keptText(undefined, "x")).toBe("");
  });
});

describe("lineOfError", () => {
  it("finds the line of invalid JSON", () => {
    expect(lineOfError('{"a": 1}')).toBeNull();
    expect(lineOfError('{\n"a": 1,\n}')).toBe(3);
  });
});
