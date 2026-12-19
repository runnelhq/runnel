import { describe, expect, it } from "vitest";
import { fillName, nextName, programSteps, proposedName, validTemplateName } from "./templates";

describe("validTemplateName", () => {
  it.each(["a", "weather", "github-hooks", "a1-b2", "x".repeat(40)])("accepts %s", (name) => {
    expect(validTemplateName(name)).toBe(true);
  });

  it.each(["", "1abc", "Abc", "a_b", "a--b", "a-", "-a", "a b", "x".repeat(41)])("rejects %j", (name) => {
    expect(validTemplateName(name)).toBe(false);
  });
});

describe("fillName", () => {
  it("replaces every {name}", () => {
    expect(fillName("{name}.workflow.yaml and {name}", "daily")).toBe("daily.workflow.yaml and daily");
  });

  it("leaves {name} beside another brace alone, as in an expression", () => {
    expect(fillName("{{name}} {{ name }} {name}}", "daily")).toBe("{{name}} {{ name }} {name}}");
  });
});

describe("nextName", () => {
  it("appends -2 to a name without a number", () => {
    expect(nextName("weather")).toBe("weather-2");
  });

  it("counts up a number at the end", () => {
    expect(nextName("weather-2")).toBe("weather-3");
    expect(nextName("weather-9")).toBe("weather-10");
  });

  it("stays within 40 characters", () => {
    expect(nextName("x".repeat(40))).toHaveLength(40);
  });
});

describe("proposedName", () => {
  it("is the id of the template if it is a valid name", () => {
    expect(proposedName({ id: "weather" })).toBe("weather");
  });

  it("is new otherwise", () => {
    expect(proposedName({ id: "Weather_Report" })).toBe("new");
  });
});

describe("programSteps", () => {
  it("finds steps that run programs or scripts, with the lines of their fields", () => {
    const content = [
      "kind: Workflow", // 1
      "actions:", // 2
      "  - id: start", // 3
      "    type: core.start", // 4
      "  - id: pack", // 5
      "    type: shell.run", // 6
      "    with:", // 7
      "      program: tar", // 8
      "      args: [-czf, out.tgz]", // 9
      "  - id: check", // 10
      '    type: "core.script"', // 11
      "    with:", // 12
      "      script: return 1", // 13
      "", // 14
      "layout: {}", // 15
    ].join("\n");
    expect(programSteps([{ path: "workflows/pack.workflow.yaml", content }])).toEqual([
      { file: "workflows/pack.workflow.yaml", step: "pack", type: "shell.run", lines: [6, 8, 9] },
      { file: "workflows/pack.workflow.yaml", step: "check", type: "core.script", lines: [11, 13] },
    ]);
  });

  it("reads files with CRLF and ignores other types", () => {
    const content = "actions:\r\n  - id: log\r\n    type: core.log\r\n  - id: run\r\n    type: shell.powershell\r\n";
    expect(programSteps([{ path: "a.workflow.yaml", content }])).toEqual([
      { file: "a.workflow.yaml", step: "run", type: "shell.powershell", lines: [5] },
    ]);
  });

  it("does not give a step without id the id of the step before", () => {
    const content = ["actions:", "  - id: log", "    type: core.log", "  - type: shell.run", "    with:", "      args:", "        - -v", "    id: late"].join("\n");
    expect(programSteps([{ path: "a.workflow.yaml", content }])).toEqual([
      { file: "a.workflow.yaml", step: "", type: "shell.run", lines: [4, 6, 7] },
    ]);
  });

  it("keeps the id of a step across lists in its fields", () => {
    const content = ["actions:", "  - id: pack", "    with:", "      args:", "        - -v", "    type: shell.run"].join("\n");
    expect(programSteps([{ path: "a.workflow.yaml", content }])).toEqual([{ file: "a.workflow.yaml", step: "pack", type: "shell.run", lines: [6] }]);
  });
});
