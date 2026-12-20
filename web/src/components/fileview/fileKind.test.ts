import { describe, expect, it } from "vitest";
import type { TestResult } from "../../tests";
import type { Workflow } from "../../workflow";
import { actionTypeOf, connectionTypeOf, fileSummary, fileTraits, statusText } from "./fileKind";

const files = ["plugins/pdf/pdf.plugin.yaml", "plugins/pdf/actions/merge.action.yaml", "actions/tidy.action.yaml"];

describe("fileTraits", () => {
  it("shows workflows and pipelines as editable graphs", () => {
    const w = fileTraits("workflows/daily.workflow.yaml", files);
    expect(w).toMatchObject({ graphKind: "workflow", isGraph: true, isAction: false, readOnly: false, editsText: true, hasCanvas: true, isForm: false });
    expect(fileTraits("pipelines/load.pipeline.yaml", files).graphKind).toBe("pipeline");
  });

  it("shows a composite action as a workflow, read only in the folder of a plugin", () => {
    expect(fileTraits("actions/tidy.action.yaml", files)).toMatchObject({ isAction: true, graphKind: "workflow", blockPlugin: null, readOnly: false });
    expect(fileTraits("plugins/pdf/actions/merge.action.yaml", files)).toMatchObject({ isAction: true, blockPlugin: "pdf", readOnly: true });
  });

  it.each([
    ["connections/db.connection.yaml", "isConnection"],
    ["triggers/nightly.trigger.yaml", "isTrigger"],
    ["plugins/pdf/pdf.plugin.yaml", "isPlugin"],
  ] as const)("opens %s as a form", (path, trait) => {
    const t = fileTraits(path, files);
    expect(t[trait]).toBe(true);
    expect(t).toMatchObject({ isForm: true, isGraph: false, editsText: true, hasCanvas: true });
  });

  it("opens project.yaml and environments as settings", () => {
    expect(fileTraits("project.yaml", files)).toMatchObject({ settingsKind: "project", isForm: true });
    expect(fileTraits("environments/prod.environment.yaml", files)).toMatchObject({ settingsKind: "environment", isForm: true });
  });

  it("previews documents and tests, and shows other files as text only", () => {
    expect(fileTraits("docs/README.md", files)).toMatchObject({ isDoc: true, editsText: true, hasCanvas: true, isForm: false });
    expect(fileTraits("tests/load.test.yaml", files)).toMatchObject({ isTest: true, editsText: true, hasCanvas: true });
    expect(fileTraits("data/in.csv", files)).toMatchObject({ fileKind: "other", editsText: false, hasCanvas: false, graphKind: null });
  });
});

describe("types", () => {
  it("names composite actions by project or plugin", () => {
    expect(actionTypeOf("actions/tidy.action.yaml", null)).toBe("project.tidy");
    expect(actionTypeOf("plugins/pdf/actions/merge.action.yaml", "pdf")).toBe("pdf.merge");
    expect(actionTypeOf("plugins/pdf/actions/merge.action.yaml", "pdf", "acme.pdf")).toBe("acme.pdf.merge");
  });

  it("reads the type of a connection", () => {
    expect(connectionTypeOf("# db\ntype: postgres\nwith: {}\n")).toBe("postgres");
    expect(connectionTypeOf("type: 'sftp'\n")).toBe("sftp");
    expect(connectionTypeOf("name: x\n")).toBe("");
    expect(connectionTypeOf()).toBe("");
  });
});

describe("statusText", () => {
  const doc = { text: "a: 1\r\nb: 2\r\n", encoding: "UTF-8" };
  const plain = { isAction: false, isTest: false, editsText: true };
  const graph: Workflow = { name: "w", kind: "workflow", actions: [{ id: "a", type: "core.log" }, { id: "b", type: "core.log" }], links: [{ from: "a", to: "b" }] };

  it("summarizes text with the cursor in the YAML view", () => {
    expect(fileSummary("x.yaml", doc.text, doc.encoding)).toBe("YAML · UTF-8 · 2 lines");
    expect(fileSummary("README.md", "one", "UTF-16")).toBe("Markdown · UTF-16 · 1 line");
    expect(statusText({ path: "w.workflow.yaml", doc, view: "yaml", traits: plain, graph, cursor: "Ln 2, Col 1" })).toBe("YAML · UTF-8 · 2 lines · Ln 2, Col 1");
    expect(statusText({ path: "a.csv", doc, view: "yaml", traits: { ...plain, editsText: false }, cursor: "Ln 2, Col 1" })).toBe("Text · UTF-8 · 2 lines");
  });

  it("counts the steps and links of a graph", () => {
    expect(statusText({ path: "w.workflow.yaml", doc, view: "canvas", traits: plain, graph })).toBe("Workflow · 2 actions · 1 links");
    expect(statusText({ path: "a.action.yaml", doc, view: "canvas", traits: { ...plain, isAction: true }, graph })).toBe("Composite action · 2 actions · 1 links");
    expect(statusText({ path: "p.pipeline.yaml", doc, view: "canvas", traits: plain, graph: { ...graph, kind: "pipeline" } })).toBe("Pipeline · 2 transforms · 1 links");
  });

  it("shows the result of a test", () => {
    const test = { status: "failed", target: { kind: "pipeline", name: "load" } } as TestResult;
    expect(statusText({ path: "t.test.yaml", doc, view: "canvas", traits: { ...plain, isTest: true }, test })).toBe("Test · pipeline load · ✖ failed");
  });
});
