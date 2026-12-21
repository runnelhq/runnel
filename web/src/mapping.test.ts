import { describe, expect, it } from "vitest";
import { mappedFile, mappedName, outgoingOrigins, renamesOf } from "./mapping";
import type { Action } from "./workflow";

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
