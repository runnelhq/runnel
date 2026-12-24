import { describe, expect, it } from "vitest";
import { connectionPerEnvironment, connectionVariables, shownPerEnvironment, withoutStep, type ConnectionScope } from "./connectionValue";

const at = (value: string, file: string, line = 4) => ({ value, file, line });
const envFile = (e: string) => `environments/${e}.environment.yaml`;

function scope(partner: Record<string, string>, project: Record<string, string> = {}, environments = ["test", "prod"]): ConnectionScope {
  const names = [...new Set(["PARTNER", ...Object.keys(project)])];
  return {
    variables: {
      environments,
      variables: names.map((name) => ({
        name,
        project: name in project ? at(project[name], "project.yaml") : null,
        environments: name === "PARTNER" ? Object.fromEntries(Object.entries(partner).map(([e, v]) => [e, at(v, envFile(e))])) : {},
        uses: [],
      })),
    },
    connections: [
      { name: "partner-ftp", type: "ftps", file: "partner-ftp.connection.yaml" },
      { name: "partner-smb", type: "smb", file: "partner-smb.connection.yaml" },
      { name: "erp-db", type: "postgres", file: "erp-db.connection.yaml" },
    ] as ConnectionScope["connections"],
    types: ["ftps", "smb"],
    params: ["TARGET"],
    environmentFile: envFile,
  };
}

describe("connectionPerEnvironment", () => {
  const of = (value: string, s: ConnectionScope) => connectionPerEnvironment(value, s)?.map((r) => [r.environment, r.name, r.type, r.problem]) ?? null;

  it("shows the connection of each environment and where it is set", () => {
    const s = scope({ test: "partner-ftp", prod: "partner-smb" });
    expect(of("${PARTNER}", s)).toEqual([["test", "partner-ftp", "ftps", undefined], ["prod", "partner-smb", "smb", undefined]]);
    expect(connectionPerEnvironment("${PARTNER}", s)?.[1]).toMatchObject({ file: envFile("prod"), line: 4 });
  });
  it("shows one line if it is the same everywhere or without environments", () => {
    expect(of("${PARTNER}", scope({}, { PARTNER: "partner-ftp" }))).toEqual([["all", "partner-ftp", "ftps", undefined]]);
    expect(of("${PARTNER}", scope({}, { PARTNER: "partner-ftp" }, []))).toEqual([["all", "partner-ftp", "ftps", undefined]]);
  });
  it("puts names together, follows variables and defaults", () => {
    expect(of("partner-${PARTNER}", scope({ test: "ftp", prod: "smb" }))?.map((r) => r[1])).toEqual(["partner-ftp", "partner-smb"]);
    expect(of("${PARTNER}", scope({ test: "${A}", prod: "partner-smb" }, { A: "partner-ftp" }))?.map((r) => r[1])).toEqual(["partner-ftp", "partner-smb"]);
    expect(of("${PARTNER:-partner-ftp}", scope({ prod: "partner-smb" }))?.map((r) => r[1])).toEqual(["partner-ftp", "partner-smb"]);
  });
  it("names the problem of an environment", () => {
    expect(of("${PARTNER}", scope({ test: "partner-ftp", prod: "partner-smbb" }))?.[1]).toEqual(["prod", "partner-smbb", undefined, "Not found"]);
    expect(of("${PARTNER}", scope({ test: "partner-ftp", prod: "erp-db" }))?.[1]).toEqual(["prod", "erp-db", "postgres", "Type does not fit this step"]);
    const missing = connectionPerEnvironment("${PARTNER}", scope({ test: "partner-ftp" }));
    expect(missing?.[1]).toEqual({ environment: "prod", name: "", problem: "PARTNER is not defined here", file: envFile("prod") });
  });
  it("is null for names only known when the run starts", () => {
    const s = scope({ test: "${env:HOST}", prod: "partner-smb" }, { LOOP: "${LOOP}", EXPR: "{{ now() }}" });
    for (const v of ["partner-ftp", "${TARGET}", "${env:X}", "{{ params.x }}", "${PARTNER}", "${LOOP}", "${EXPR}", "${UNKNOWN}", "a-${", "$${PARTNER}"]) expect([v, of(v, s)]).toEqual([v, null]);
  });
});

it("offers the variables that name a fitting connection somewhere", () => {
  const s = scope({ test: "partner-ftp", prod: "typo" }, { DB: "erp-db", TARGET: "partner-ftp", SAME: "partner-smb", TEXT: "hello" });
  expect(connectionVariables(s)).toEqual([{ value: "${PARTNER}", types: ["ftps"] }, { value: "${SAME}", types: ["smb"] }]);
});

it("knows the messages the lines show", () => {
  for (const m of [
    'action "list": environment "prod": connection "x" not found (no file x.connection.yaml in the project; connections: a)',
    'transform "q": environments "a", "b": connection "erp" is of type postgres; csv needs smb',
    'transform "q": connection "erp" not found (no file)',
    'transform "q": environment "prod": the connection is not known: variable "DB" is not defined',
    'variable "PARTNER" is not defined in environment "prod"',
  ]) expect(shownPerEnvironment(m)).toBe(true);
  expect(shownPerEnvironment('action "list": the connection is only known when the run starts; it is checked then')).toBe(false);
  expect(withoutStep('action "list": the connection is only known')).toBe("The connection is only known");
});
