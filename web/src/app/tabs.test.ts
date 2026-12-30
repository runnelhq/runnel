import { describe, expect, it } from "vitest";
import type { VariablesInfo } from "../reference";
import { filesOf, nextActive, reloadAfterSave, variableWarning } from "./tabs";

describe("nextActive", () => {
  const tabs = ["a", "b", "c", "d"];
  it("keeps an active tab that stays open", () => {
    expect(nextActive(tabs, new Set(["b"]), "a")).toBe("a");
    expect(nextActive(tabs, new Set(["b"]), null)).toBeNull();
  });
  it("passes to the next tab that stays open, else to the one before", () => {
    expect(nextActive(tabs, new Set(["b", "c"]), "b")).toBe("d");
    expect(nextActive(tabs, new Set(["c", "d"]), "d")).toBe("b");
    expect(nextActive(tabs, new Set(tabs), "a")).toBeNull();
  });
});

describe("reloadAfterSave", () => {
  it("loads what shows a saved file again", () => {
    expect(reloadAfterSave("project.yaml", true)).toEqual(["saved", "project"]);
    expect(reloadAfterSave("environments/dev.environment.yaml", true)).toEqual(["saved", "project"]);
    expect(reloadAfterSave("connections/erp.connection.yaml", true)).toEqual(["saved", "tree"]);
    expect(reloadAfterSave("triggers/nightly.trigger.yaml", true)).toEqual(["saved"]);
    expect(reloadAfterSave("plugins/x/x.plugin.yaml", true)).toEqual(["saved", "tree"]);
    expect(reloadAfterSave("actions/archive.action.yaml", true)).toEqual(["saved", "tree", "catalog"]);
    expect(reloadAfterSave("workflows/a.workflow.yaml", true)).toEqual(["saved"]);
  });
  it("loads neither tree nor catalog for a file only opened", () => {
    expect(reloadAfterSave("actions/archive.action.yaml", false)).toEqual(["saved"]);
    expect(reloadAfterSave("connections/erp.connection.yaml", false)).toEqual(["saved"]);
    expect(reloadAfterSave("project.yaml", false)).toEqual(["saved", "project"]);
  });
});

describe("filesOf", () => {
  it("collects the files of the tree", () => {
    const tree = {
      name: "",
      path: "",
      type: "dir" as const,
      children: [
        { name: "README.md", path: "README.md", type: "file" as const },
        { name: "workflows", path: "workflows", type: "dir" as const, children: [{ name: "a.workflow.yaml", path: "workflows/a.workflow.yaml", type: "file" as const }] },
      ],
    };
    expect([...filesOf(tree)]).toEqual(["README.md", "workflows/a.workflow.yaml"]);
    expect(filesOf(null).size).toBe(0);
  });
});

describe("variableWarning", () => {
  const variables: VariablesInfo = {
    environments: ["dev", "prod"],
    variables: [
      { name: "HOST", project: null, environments: { dev: { value: "x" } as never }, uses: [{ file: "w.yaml", line: 3, column: 1 }] },
      { name: "PORT", project: null, environments: {}, uses: [{ file: "w.yaml", line: 4, column: 1, parameter: true }] },
    ],
  };
  it("lists the variables not set for the environments of the file", () => {
    expect(variableWarning(variables, "project.yaml", 0)).toEqual({ count: 1, text: "⚠ HOST is used, but not set for prod (w.yaml:3)" });
    expect(variableWarning(variables, "environments/dev.environment.yaml", 0)).toBeNull();
    expect(variableWarning(variables, "environments/prod.environment.yaml", 0)?.count).toBe(1);
    expect(variableWarning(variables, "workflows/a.workflow.yaml", 3)).toBeNull();
    expect(variableWarning(null, "project.yaml", 3)).toBeNull();
  });
  it("counts the missing values of secrets at project.yaml", () => {
    const none: VariablesInfo = { environments: [], variables: [] };
    expect(variableWarning(none, "project.yaml", 1)).toEqual({ count: 1, text: "⚠ 1 value of secrets missing (section Secrets)" });
    expect(variableWarning(none, "project.yaml", 2)?.text).toBe("⚠ 2 values of secrets missing (section Secrets)");
  });
});
