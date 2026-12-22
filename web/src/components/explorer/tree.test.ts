import { describe, expect, it } from "vitest";
import type { Entry } from "../../files";
import { baseName, dropTarget, entryInfo, flatten, parentOf, segments, testsIn, treeKey, visibleRows } from "./tree";

const file = (path: string, kind: Entry["kind"] = "other"): Entry => ({ name: baseName(path), path, type: "file", kind });
const dir = (path: string, children: Entry[] = []): Entry => ({ name: baseName(path), path, type: "dir", children });

const pdf = dir("plugins/pdf", [file("plugins/pdf/pdf.plugin.yaml", "plugin"), file("plugins/pdf/pdf.exe", "binary")]);
const tests = dir("tests", [file("tests/b.test.yaml", "test"), dir("tests/sub", [file("tests/sub/a.test.yaml", "test")]), file("tests/data.csv")]);
const root = dir("", [dir("plugins", [pdf]), tests, file("project.yaml", "project")]);

describe("paths", () => {
  it("splits folder and name", () => {
    expect(parentOf("a/b/c.yaml")).toBe("a/b");
    expect(parentOf("c.yaml")).toBe("");
    expect(baseName("a/b/c.yaml")).toBe("c.yaml");
    expect(baseName("c.yaml")).toBe("c.yaml");
  });

  it("orders a folder before the folders inside it", () => {
    expect(["b", "a/z", "a", "a-b"].sort(segments)).toEqual(["a", "a/z", "a-b", "b"]);
  });
});

describe("tree", () => {
  it("lists all entries depth first", () => {
    expect(flatten(root).map((e) => e.path)).toEqual([
      "plugins",
      "plugins/pdf",
      "plugins/pdf/pdf.plugin.yaml",
      "plugins/pdf/pdf.exe",
      "tests",
      "tests/b.test.yaml",
      "tests/sub",
      "tests/sub/a.test.yaml",
      "tests/data.csv",
      "project.yaml",
    ]);
    expect(flatten(null)).toEqual([]);
  });

  it("finds the tests of a folder and its subfolders, sorted", () => {
    expect(testsIn(tests)).toEqual(["tests/b.test.yaml", "tests/sub/a.test.yaml"]);
    expect(testsIn(pdf)).toEqual([]);
  });
});

describe("rows", () => {
  it("opens the overview of a plugin from its folder", () => {
    expect(entryInfo(pdf)).toEqual({ isDir: true, isPluginDir: true, pluginFile: "plugins/pdf/pdf.plugin.yaml", binary: false, dropDir: "plugins/pdf" });
    expect(entryInfo(tests)).toMatchObject({ isDir: true, isPluginDir: false, pluginFile: null, dropDir: "tests" });
  });

  it("drops onto a file into its folder; binary files do not open", () => {
    expect(entryInfo(file("plugins/pdf/pdf.exe", "binary"))).toMatchObject({ isDir: false, binary: true, dropDir: "plugins/pdf" });
    expect(entryInfo(file("project.yaml", "project"))).toMatchObject({ binary: false, dropDir: "" });
  });

  it("drops only into another folder, not into itself or a folder inside it", () => {
    const sub = dir("tests/sub");
    expect(dropTarget(sub, "tests")).toBeNull();
    expect(dropTarget(sub, "tests/sub")).toBeNull();
    expect(dropTarget(sub, "tests/sub/deeper")).toBeNull();
    expect(dropTarget(sub, "")).toBe("");
    expect(dropTarget(sub, "tests/subway")).toBe("tests/subway");
    expect(dropTarget(file("tests/b.test.yaml"), "plugins")).toBe("plugins");
  });
});

describe("the keys of the tree", () => {
  const tree = [dir("a", [dir("a/b", [file("a/b/x")]), file("a/y")]), dir("empty", []), file("z")];
  const openDirs = new Set(["a", "empty"]);
  const isOpen = (p: string) => openDirs.has(p);
  const rows = visibleRows(tree, isOpen);
  const press = (key: string, path: string) => treeKey(key, path, rows, isOpen);

  it("the rows of open folders only", () => {
    expect(rows.map((r) => r.entry.path)).toEqual(["a", "a/b", "a/y", "empty", "z"]);
  });

  it("up, down, Home and End go over the visible rows and stop at the ends", () => {
    expect(press("ArrowDown", "a/b")).toEqual({ go: "a/y" });
    expect(press("ArrowUp", "empty")).toEqual({ go: "a/y" });
    expect(press("ArrowDown", "z")).toBe("stay");
    expect(press("ArrowUp", "a")).toBe("stay");
    expect(press("Home", "z")).toEqual({ go: "a" });
    expect(press("End", "a")).toEqual({ go: "z" });
  });

  it("right opens a folder, then enters it; left closes it, then goes to its folder", () => {
    expect(press("ArrowRight", "a/b")).toEqual({ open: true });
    expect(press("ArrowRight", "a")).toEqual({ go: "a/b" });
    expect(press("ArrowRight", "empty")).toBe("stay");
    expect(press("ArrowRight", "z")).toBe("stay");
    expect(press("ArrowLeft", "a")).toEqual({ open: false });
    expect(press("ArrowLeft", "a/y")).toEqual({ go: "a" });
    expect(press("ArrowLeft", "a/b")).toEqual({ go: "a" });
    expect(press("ArrowLeft", "z")).toBe("stay");
  });

  it("other keys and unknown rows are left alone", () => {
    expect(press("Enter", "a")).toBeNull();
    expect(press("ArrowDown", "gone")).toBeNull();
  });
});
