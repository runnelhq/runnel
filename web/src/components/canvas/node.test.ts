import { describe, expect, it } from "vitest";
import type { Problem } from "../../workflow";
import { popoverSpace, renameError, severityRank } from "./node";

const problem = (severity: Problem["severity"]): Problem => ({ file: "f", severity, message: "m" });

describe("node", () => {
  it("takes the worst severity", () => {
    expect(severityRank([])).toBeNull();
    expect(severityRank([problem("warning")])).toBe("warning");
    expect(severityRank([problem("warning"), problem("error")])).toBe("error");
  });

  it("puts the popover where there is more room", () => {
    expect(popoverSpace(100, 52, 800)).toBe(800 - 152 - 20);
    expect(popoverSpace(700, 52, 800)).toBe(-(700 - 20));
    expect(popoverSpace(780, 52, 800)).toBe(-760);
  });

  it("checks a new id", () => {
    const taken = new Set(["log", "other"]);
    expect(renameError("log", "log", taken)).toBeNull();
    expect(renameError("new-1", "log", taken)).toBeNull();
    expect(renameError("other", "log", taken)).toBe("“other” is already used");
    expect(renameError("1st", "log", taken)).toBe("Use letters, digits, - and _, starting with a letter");
    expect(renameError("", "log", taken)).not.toBeNull();
  });
});
