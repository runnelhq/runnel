import { describe, expect, it } from "vitest";
import type { ConnectionType } from "../catalog";
import { groupTypes } from "./ConnectionTypePick";

const t = (type: string, label: string, more: Partial<ConnectionType> = {}): ConnectionType => ({ type, label, description: `About ${label}`, ...more });
const types = [
  t("sqlite", "SQLite", { group: "databases" }),
  t("sftp", "SFTP", { group: "files" }),
  t("acme", "ACME ERP", { plugin: "acme" }),
  t("ftp", "FTP", { group: "files" }),
  t("http", "HTTP API", { group: "web" }),
  t("odd", "Odd one"),
];

describe("groupTypes", () => {
  it("lists the types by group in a fixed order, each sorted by label; plugins and unknown groups last", () => {
    expect(groupTypes(types, "").map((g) => [g.label, g.types.map((c) => c.type)])).toEqual([
      ["Files", ["ftp", "sftp"]],
      ["Databases", ["sqlite"]],
      ["Web and mail", ["http"]],
      ["Plugins", ["acme"]],
      ["Other", ["odd"]],
    ]);
  });

  it("searches type, label and description and leaves out empty groups", () => {
    expect(groupTypes(types, " SQL ").map((g) => g.label)).toEqual(["Databases"]);
    expect(groupTypes(types, "about acme").flatMap((g) => g.types.map((c) => c.type))).toEqual(["acme"]);
    expect(groupTypes(types, "http").flatMap((g) => g.types.map((c) => c.type))).toEqual(["http"]);
    expect(groupTypes(types, "nothing")).toEqual([]);
  });
});
