import { describe, expect, it } from "vitest";
import {
  blockFile,
  blockKindOf,
  blockLabel,
  blockName,
  blockNameProblem,
  blocksOf,
  decode,
  encode,
  EncodeError,
  fullPath,
  kindOf,
  movedPath,
  projectTemplate,
  suffixOf,
  tabName,
  template,
} from "./files";

describe("building blocks by file name (ADR 0032)", () => {
  it.each([
    ["workflows/daily.workflow.yaml", "workflow", "daily"],
    ["crm/erp.connection.yaml", "connection", "erp"],
    ["plugins/pdf/pdf.plugin.yaml", "plugin", "pdf"],
    ["actions/archive.action.yaml", "action", "archive"],
  ] as const)("%s is the %s %s", (path, kind, name) => {
    expect(blockKindOf(path)).toBe(kind);
    expect(blockName(path)).toBe(name);
    expect(suffixOf(path)).toBe(`.${kind}.yaml`);
  });

  it("needs a name before the ending", () => {
    expect(blockKindOf("workflows/.workflow.yaml")).toBeNull();
    expect(blockKindOf("workflow.yaml")).toBeNull();
    expect(blockName("data/list.yaml")).toBe("list");
    expect(suffixOf("data/list.yaml")).toBe("");
  });

  it("lists the blocks of a kind sorted by name", () => {
    const files = ["b/z.workflow.yaml", "a/a.workflow.yaml", "a.pipeline.yaml", "c/m.workflow.yaml"];
    expect(blocksOf(files, "workflow")).toEqual([
      { name: "a", path: "a/a.workflow.yaml", folder: "a" },
      { name: "m", path: "c/m.workflow.yaml", folder: "c" },
      { name: "z", path: "b/z.workflow.yaml", folder: "b" },
    ]);
  });

  it("finds the file of a block, or where it would be", () => {
    const files = ["crm/erp.connection.yaml"];
    expect(blockFile("connection", "erp", files)).toBe("crm/erp.connection.yaml");
    expect(blockFile("connection", "mail", files)).toBe("connections/mail.connection.yaml");
    expect(blockFile("plugin", "pdf", files)).toBe("plugins/pdf/pdf.plugin.yaml");
  });

  it("labels a block with its folder", () => {
    expect(blockLabel("erp", "crm/erp.connection.yaml")).toBe("erp · crm/");
    expect(blockLabel("erp", "erp.connection.yaml")).toBe("erp");
    expect(blockLabel("erp")).toBe("erp");
  });

  it("checks names of blocks", () => {
    expect(blockNameProblem("daily-report2")).toBeNull();
    expect(blockNameProblem("")).toBe("The name is empty");
    expect(blockNameProblem("Daily")).not.toBeNull();
    expect(blockNameProblem("2daily")).not.toBeNull();
  });
});

describe("kindOf", () => {
  it.each([
    [":runs", "runs"],
    [":state", "state"],
    ["project.yaml", "project"],
    ["sub/project.yaml", "other"],
    ["tests/a.test.yaml", "test"],
    [".test.yaml", "other"],
    ["docs/README.md", "document"],
    ["img/logo.SVG", "image"],
    ["plugins/pdf/pdf.exe", "binary"],
    ["data/in.csv", "other"],
    ["e.environment.yaml", "environment"],
  ] as const)("%s is %s", (path, kind) => {
    expect(kindOf(path)).toBe(kind);
  });
});

describe("paths", () => {
  it("names tabs by their file", () => {
    expect(tabName("workflows/daily.workflow.yaml")).toBe("daily.workflow.yaml");
    expect(tabName(":runs")).toBe("Runs");
  });

  it("joins full paths with the separator of the project folder", () => {
    expect(fullPath("C:\\Projects\\demo\\", "workflows/a.workflow.yaml")).toBe("C:\\Projects\\demo\\workflows\\a.workflow.yaml");
    expect(fullPath("/home/me/demo", "workflows/a.workflow.yaml")).toBe("/home/me/demo/workflows/a.workflow.yaml");
  });

  it("moves paths with their folder", () => {
    expect(movedPath("a/b.yaml", "a/b.yaml", "c/b.yaml")).toBe("c/b.yaml");
    expect(movedPath("a/x/b.yaml", "a", "z")).toBe("z/x/b.yaml");
    expect(movedPath("ab/b.yaml", "a", "z")).toBe("ab/b.yaml");
  });
});

describe("encodings", () => {
  const bytes = (...b: number[]) => new Uint8Array(b);

  it.each([
    ["UTF-8", bytes(0x68, 0xc3, 0xa4)],
    ["UTF-8 with BOM", bytes(0xef, 0xbb, 0xbf, 0x68, 0xc3, 0xa4)],
    ["UTF-16 LE", bytes(0xff, 0xfe, 0x68, 0x00, 0xe4, 0x00)],
    ["UTF-16 BE", bytes(0xfe, 0xff, 0x00, 0x68, 0x00, 0xe4)],
    ["Windows-1252", bytes(0x68, 0xe4)],
  ])("reads and writes %s", (encoding, raw) => {
    const read = decode(raw);
    expect(read).toEqual({ text: "hä", encoding });
    expect(encode(read.text, encoding)).toEqual(raw);
  });

  it("writes the characters of Windows-1252 that differ from Latin-1", () => {
    expect(encode("€–", "Windows-1252")).toEqual(bytes(0x80, 0x96));
  });

  it("does not replace a character Windows-1252 cannot hold", () => {
    expect(() => encode("ab\nc✓", "Windows-1252")).toThrow(EncodeError);
    expect(() => encode("ab\nc✓", "Windows-1252")).toThrow(/line 2, column 2/);
  });
});

describe("new files", () => {
  it("labels a new building block after its name", () => {
    expect(template("action", "send-daily_report")).toContain("label: Send Daily Report\n");
  });

  it("names a new project.yaml after its folder", () => {
    expect(projectTemplate("C:\\Projects\\My Demo!")).toBe("kind: Project\napiVersion: runnel/v1\nname: My-Demo\n");
    expect(projectTemplate(null)).toContain("name: project\n");
  });
});
