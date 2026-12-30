import { describe, expect, it } from "vitest";
import type { Descriptor } from "../../catalog";
import { nodeWidth, type Workflow } from "../../workflow";
import { buildGraph, canConnect, cardPlace, middleOfLink, newLink, nodeIds, noteNodes, sameSet, snap, splitNodes } from "./graph";

const wf = (links: Workflow["links"], kind?: Workflow["kind"]): Workflow => ({
  name: "w",
  kind,
  actions: [
    { id: "a", type: "core.log" },
    { id: "b", type: "core.log" },
    { id: "c", type: "core.log" },
  ],
  links,
});

describe("small helpers", () => {
  it("snaps to the grid of 8 px", () => {
    expect(snap(3)).toBe(0);
    expect(snap(5)).toBe(8);
    expect(snap(-13)).toBe(-16);
  });

  it("compares a set with a list", () => {
    expect(sameSet(new Set(["a", "b"]), ["b", "a"])).toBe(true);
    expect(sameSet(new Set(["a"]), ["a", "b"])).toBe(false);
  });

  it("tells notes from steps in a selection", () => {
    const nodes = nodeIds({ actions: ["a"], links: [2], notes: [0, 3] });
    expect(nodes).toEqual(["a", "note:0", "note:3"]);
    expect(splitNodes(nodes)).toEqual({ actions: ["a"], notes: [0, 3] });
    expect(splitNodes(undefined)).toEqual({ actions: [], notes: [] });
  });

  it("puts notes behind the steps, also when selected", () => {
    const [plain, sized] = noteNodes({ name: "w", notes: [{ x: 8, y: 16, text: "One\nTwo" }, { x: 0, y: 0, width: 80, height: 40, text: "" }] }, undefined);
    expect(plain).toMatchObject({ id: "note:0", width: 240, height: undefined, ariaLabel: "Note: One" });
    expect(plain.zIndex! + 1000).toBeLessThan(0); // React Flow adds 1000 to the selected node
    expect(sized).toMatchObject({ id: "note:1", width: 80, height: 40 });
  });

  it("finds the middle of a link on the grid", () => {
    const nodes = [
      { id: "a", position: { x: 0, y: 0 } },
      { id: "b", position: { x: 400, y: 100 } },
    ];
    const edges = [{ id: "0", source: "a", target: "b" }];
    expect(middleOfLink(nodes, edges, "0")).toEqual({ x: snap((nodeWidth + 400) / 2 - nodeWidth / 2), y: 48 });
    expect(middleOfLink(nodes, edges, "1")).toBeNull();
  });

  it("puts the card below the sign, or above it in the lower half", () => {
    const box = { left: 100, top: 100, bottom: 700, width: 1000, height: 600 };
    expect(cardPlace(box, { left: 300, top: 200, bottom: 220 })).toEqual({ left: 160, top: 128 });
    expect(cardPlace(box, { left: 300, top: 600, bottom: 620 })).toEqual({ left: 160, bottom: 108 });
    expect(cardPlace(box, { left: 1090, top: 200, bottom: 220 }).left).toBe(572);
    expect(cardPlace(box, { left: 50, top: 200, bottom: 220 }).left).toBe(8);
  });
});

describe("links drawn on the canvas", () => {
  it("allows no link to the same action and no second success link in workflows", () => {
    const w = wf([{ from: "a", to: "b" }]);
    expect(canConnect(w, { source: "a", target: "a" })).toBe(false);
    expect(canConnect(w, { source: "a", target: "b" })).toBe(false);
    expect(canConnect(wf([{ from: "a", to: "b", when: "failure" }]), { source: "a", target: "b" })).toBe(true);
    expect(canConnect(w, { source: "b", target: "c" })).toBe(true);
  });

  it("allows no second link, no cycle and one info link per transform in pipelines", () => {
    const p = wf([{ from: "a", to: "b" }], "pipeline");
    expect(canConnect(p, { source: "a", target: "b" })).toBe(false);
    expect(canConnect(p, { source: "b", target: "a" })).toBe(false);
    expect(canConnect(p, { source: "a", target: "c", targetHandle: "info" })).toBe(true);
    const info = wf([{ from: "a", to: "c", type: "info" }], "pipeline");
    expect(canConnect(info, { source: "b", target: "c", targetHandle: "info" })).toBe(false);
  });

  it("makes data and info links in pipelines and loop links back in workflows", () => {
    expect(newLink(wf([], "pipeline"), { source: "a", target: "b" })).toEqual({ from: "a", to: "b", type: "data" });
    expect(newLink(wf([], "pipeline"), { source: "a", target: "b", targetHandle: "info" })).toEqual({ from: "a", to: "b", type: "info" });
    expect(newLink(wf([{ from: "a", to: "b" }]), { source: "b", target: "a" })).toEqual({ from: "b", to: "a", loop: true });
    expect(newLink(wf([]), { source: "a", target: "b" })).toEqual({ from: "a", to: "b" });
  });
});

describe("buildGraph", () => {
  const base = { problems: [], catalog: new Map<string, Descriptor>(), editable: true, onShowInYAML: () => undefined, finishRename: () => undefined };

  it("makes a node per action (the first of duplicate ids) and an edge per link between them", () => {
    const w: Workflow = {
      name: "w",
      actions: [
        { id: "a", type: "core.log" },
        { id: "a", type: "core.log" },
        { id: "b", type: "core.log", forEach: "{{ x }}" },
      ],
      links: [
        { from: "a", to: "b" },
        { from: "a", to: "gone" },
        { from: "b", to: "a", loop: true },
      ],
      layout: { a: { x: 8, y: 16 }, b: { x: 200, y: 16 } },
    };
    const g = buildGraph({ ...base, workflow: w });
    expect(g.auto).toBe("none");
    expect(g.computed.map((n) => [n.id, n.position])).toEqual([
      ["a", { x: 8, y: 16 }],
      ["b", { x: 200, y: 16 }],
    ]);
    expect(g.computed[1].data.forEach).toBe(true);
    expect(g.computedEdges.map((e) => [e.id, e.source, e.target, e.data?.kind, e.data?.loop])).toEqual([
      ["0", "a", "b", "success", undefined],
      ["2", "b", "a", "success", true],
    ]);
  });

  it("marks links with an error and shows a join only when it differs from the default", () => {
    const w: Workflow = {
      name: "w",
      actions: [
        { id: "a", type: "core.log", join: "all" },
        { id: "b", type: "core.log", join: "first" },
      ],
      links: [{ from: "a", to: "b" }],
    };
    const g = buildGraph({ ...base, workflow: w, problems: [{ file: "f", path: "$.links[0].to", severity: "error", message: "x" }] });
    expect(g.computed.map((n) => n.data.join)).toEqual([undefined, "first"]);
    expect(g.computedEdges[0].data?.invalid).toBe(true);
    expect(g.auto).toBe("all");
  });

  it("labels the data links of an executor with their output and names its pipeline above it (mockup S56b, state executor)", () => {
    const w: Workflow = {
      name: "p",
      kind: "pipeline",
      actions: [
        { id: "each", type: "core.pipeline-executor", with: { pipeline: "letter", rows: "sent" } },
        { id: "sent", type: "core.log" },
        { id: "done", type: "core.dummy" },
        { id: "failed", type: "core.log" },
        { id: "next", type: "core.dummy" },
      ],
      links: [
        { from: "each", to: "sent" },
        { from: "each", to: "done" },
        { from: "each", to: "failed", type: "error" },
        { from: "done", to: "next" },
      ],
    };
    const g = buildGraph({ ...base, workflow: w });
    expect(g.computed[0].data.mapped).toBe("letter");
    expect(g.computedEdges.map((e) => [e.data?.executor, e.data?.output])).toEqual([
      ["core.pipeline-executor", "rows"],
      ["core.pipeline-executor", "main"],
      ["core.pipeline-executor", undefined],
      [undefined, undefined],
    ]);
  });
});
