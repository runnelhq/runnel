import { describe, expect, it } from "vitest";
import { cannotInsert, closesCycle, kindOfLink, linkKind, newActionId, pathIndex, splitLink, splitNote, usedFields, type Link, type Workflow } from "./workflow";

const wf = (links: Link[], kind: Workflow["kind"] = "workflow"): Workflow => ({
  kind,
  name: "w",
  actions: ["a", "b", "c"].map((id) => ({ id, type: "core.log" })),
  links,
});

describe("kinds of links", () => {
  it.each([
    [undefined, "success"],
    ["success", "success"],
    ["failure", "failure"],
    ["always", "always"],
    ["{{ steps.a.outputs.ok }}", "expression"],
  ] as const)("a workflow link when %s is %s", (when, kind) => {
    expect(linkKind(when)).toBe(kind);
  });

  it("takes the type of a pipeline link", () => {
    expect(kindOfLink({ from: "a", to: "b", type: "error" })).toBe("error");
    expect(kindOfLink({ from: "a", to: "b", type: "info" })).toBe("info");
    expect(kindOfLink({ from: "a", to: "b", type: "data" })).toBe("data");
    expect(kindOfLink({ from: "a", to: "b", when: "failure" })).toBe("failure");
  });
});

describe("pathIndex", () => {
  it("reads the index of a step or link from a path of the file", () => {
    expect(pathIndex("$.actions[2].with", "actions")).toBe(2);
    expect(pathIndex("$.'transforms'[10]", "transforms")).toBe(10);
    expect(pathIndex("$.links[0]", "actions")).toBeNull();
    expect(pathIndex(undefined, "links")).toBeNull();
  });
});

describe("newActionId", () => {
  it("takes the lowest free number for the name of the type", () => {
    const w: Workflow = { name: "w", actions: [{ id: "log-1", type: "core.log" }, { id: "log-3", type: "core.log" }] };
    expect(newActionId(w, "core.log")).toBe("log-2");
    expect(newActionId(w, "shell.run")).toBe("run-1");
  });
});

describe("closesCycle", () => {
  it("is true when the target already leads back", () => {
    expect(closesCycle(wf([{ from: "a", to: "b" }, { from: "b", to: "c" }]), "c", "a")).toBe(true);
    expect(closesCycle(wf([]), "a", "a")).toBe(true);
  });

  it("ignores loop links and disabled links", () => {
    expect(closesCycle(wf([{ from: "a", to: "b", loop: true }]), "b", "a")).toBe(false);
    expect(closesCycle(wf([{ from: "a", to: "b", disabled: true }]), "b", "a")).toBe(false);
    expect(closesCycle(wf([{ from: "a", to: "b" }]), "a", "c")).toBe(false);
  });
});

describe("splitting a link", () => {
  it("keeps the condition before and the loop after the new step in a workflow", () => {
    const w = wf([{ from: "a", to: "c", when: "failure", loop: true, disabled: true }]);
    expect(splitLink(w, 0, "b")).toEqual({
      deleteLinks: [0],
      addLinks: [
        { from: "a", to: "b", when: "failure", disabled: true },
        { from: "b", to: "c", loop: true },
      ],
    });
  });

  it("keeps an error link before and an info link after the new transform in a pipeline", () => {
    expect(splitLink(wf([{ from: "a", to: "c", type: "error" }], "pipeline"), 0, "b").addLinks).toEqual([
      { from: "a", to: "b", type: "error" },
      { from: "b", to: "c", type: "data" },
    ]);
    expect(splitLink(wf([{ from: "a", to: "c", type: "info" }], "pipeline"), 0, "b").addLinks).toEqual([
      { from: "a", to: "b", type: "data" },
      { from: "b", to: "c", type: "info" },
    ]);
  });

  it("says where the kind of the link stays", () => {
    const w = wf([]);
    expect(splitNote(w, { from: "a", to: "c", when: "always" }, "b")).toBe("Always stays on a → b");
    expect(splitNote(w, { from: "a", to: "c", loop: true }, "b")).toBe("the loop stays on b → c");
    expect(splitNote(w, { from: "a", to: "c" }, "b")).toBeNull();
  });

  it("does not put a start or a source between two steps", () => {
    expect(cannotInsert("workflow", "core.start", undefined)).toMatch(/no input/);
    expect(cannotInsert("workflow", "core.log", undefined)).toBeNull();
    expect(cannotInsert("pipeline", "csv.input", "input")).toMatch(/no input/);
    expect(cannotInsert("pipeline", "csv.output", "output")).toMatch(/no output/);
    expect(cannotInsert("pipeline", "core.filter", "transform")).toBeNull();
  });
});

describe("usedFields", () => {
  it("collects texts and the fields of record in expressions", () => {
    const used = usedFields({ condition: "{{ record.amount > 0 && record.Name_2 != '' }}", fields: ["id", { name: "total" }] });
    expect([...used].sort()).toEqual(["Name_2", "amount", "id", "total", "{{ record.amount > 0 && record.Name_2 != '' }}"].sort());
  });
});
