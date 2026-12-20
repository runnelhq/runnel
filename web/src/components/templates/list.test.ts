import { describe, expect, it } from "vitest";
import type { TemplateSummary } from "../../templates";
import { countOf, day, plural, shownTemplates } from "./list";

const t = (id: string, kind: TemplateSummary["kind"], name: string, description = ""): TemplateSummary => ({ id, kind, name, description, minVersion: "1.0.0" });
const all = [t("csv-import", "pipeline", "CSV import", "Reads a CSV file"), t("daily", "workflow", "Daily archive", "Moves files"), t("crm", "solution", "CRM sync", "Syncs contacts")];

describe("shownTemplates", () => {
  it("filters by kind and by name, description or id, ignoring case", () => {
    expect(shownTemplates(all, "all", "").map((x) => x.id)).toEqual(["csv-import", "daily", "crm"]);
    expect(shownTemplates(all, "workflow", "").map((x) => x.id)).toEqual(["daily"]);
    expect(shownTemplates(all, "all", "  CSV ").map((x) => x.id)).toEqual(["csv-import"]);
    expect(shownTemplates(all, "all", "contacts").map((x) => x.id)).toEqual(["crm"]);
    expect(shownTemplates(all, "all", "crm").map((x) => x.id)).toEqual(["crm"]);
    expect(shownTemplates(all, "pipeline", "daily")).toEqual([]);
  });
});

describe("countOf", () => {
  it("counts the templates of a kind", () => {
    expect(countOf(all, "all")).toBe(3);
    expect(countOf(all, "solution")).toBe(1);
    expect(countOf([], "pipeline")).toBe(0);
  });
});

describe("plural and day", () => {
  it("formats counts and dates", () => {
    expect(plural(1, "file")).toBe("1 file");
    expect(plural(0, "file")).toBe("0 files");
    expect(plural(3, "variable")).toBe("3 variables");
    expect(day(undefined)).toBe("");
    expect(day("2026-03-03T10:00:00Z")).toBe("3 Mar 2026");
  });
});
