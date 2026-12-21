import { describe, expect, it } from "vitest";
import { sidePanelOf } from "./sidePanel";

// The lower part of the sidebar follows the path of the active tab (E36): it stays while
// the file loads and does not use a target of the tab before.

const wf = "workflows/hello.workflow.yaml";

describe("sidePanelOf", () => {
  it("shows the palette with the hint without a file and on the runs", () => {
    expect(sidePanelOf(null, false, null, null)).toEqual({ panel: "palette", palette: null, reference: null });
    const old = { path: wf, kind: "workflow" as const, editable: true, hasStart: true };
    expect(sidePanelOf("runs", true, old, null).palette).toBeNull();
  });

  it("waits until the remembered tabs are back", () => {
    expect(sidePanelOf(undefined, false, null, null)).toEqual({ panel: "pending", palette: null, reference: null });
  });

  it("shows the palette of a workflow, pipeline or composite action while it loads", () => {
    expect(sidePanelOf(wf, false, null, null)).toEqual({ panel: "palette", palette: { path: wf, kind: "workflow", editable: false, hasStart: false }, reference: null });
    expect(sidePanelOf("p/x.pipeline.yaml", false, null, null).palette?.kind).toBe("pipeline");
    expect(sidePanelOf("actions/load.action.yaml", false, null, null).palette?.kind).toBe("workflow");
  });

  it("uses the target the file reported, not the one of the tab before", () => {
    const own = { path: wf, kind: "workflow" as const, editable: true, hasStart: true };
    expect(sidePanelOf(wf, false, own, null).palette).toBe(own);
    const before = { path: "workflows/other.workflow.yaml", kind: "workflow" as const, editable: true, hasStart: false };
    expect(sidePanelOf(wf, false, before, null).palette).toMatchObject({ path: wf, editable: false });
  });

  it("keeps the place of the reference while its file loads", () => {
    const ref = { path: "project.yaml", kind: "project" as const, text: "kind: Project" };
    expect(sidePanelOf("project.yaml", false, null, null)).toEqual({ panel: "reference", palette: null, reference: null });
    expect(sidePanelOf("project.yaml", false, null, ref).reference).toBe(ref);
    for (const p of ["environments/dev.environment.yaml", "triggers/t.trigger.yaml", "connections/db.connection.yaml", "tests/t.test.yaml"]) {
      expect(sidePanelOf(p, false, null, ref)).toEqual({ panel: "reference", palette: null, reference: null });
    }
  });

  it("shows nothing below the explorer for documents and other files", () => {
    const old = { path: wf, kind: "workflow" as const, editable: true, hasStart: true };
    for (const p of ["README.md", "images/logo.png", "plugins/x/x.plugin.yaml", "data/in.csv"]) {
      expect(sidePanelOf(p, false, old, null).panel).toBeNull();
    }
  });
});
