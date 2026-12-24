import type { ConnectionInfo, VariablesInfo } from "./reference";

/*
 * What a connection named by variables is in each environment (E57b, mockup
 * design/mockups/e57b-connection-variable.html), with the rules of the check on the server
 * (internal/check/connectionrefs.go).
 */

/** The connection of a step in one environment. */
export interface EnvironmentConnection {
  /** The environment; "all" if it is the same in every one, or without environments. */
  environment: string;
  /** The name of the connection; empty if a variable is not defined there. */
  name: string;
  type?: string;
  /** Why the step cannot use it there. */
  problem?: string;
  /** Where to change it: the variable, or the environment that lacks it. */
  file?: string;
  line?: number;
}

/** What names are resolved with: the variables and connections of the project, the types the step accepts. */
export interface ConnectionScope {
  variables: VariablesInfo;
  connections: ConnectionInfo[];
  /** Empty: any type. */
  types: string[];
  /** The parameters of the workflow or pipeline: their values are only known when the run starts. */
  params: string[];
  /** The file of an environment, e.g. "environments/prod.environment.yaml". */
  environmentFile: (name: string) => string;
}

/** Whether a value has ${…} or {{ … }}. */
export const isDynamic = (value: string) => /\$\{|\{\{/.test(value);

const reference = /\$\{([^}]*)\}/g;

/**
 * The connection a name with variables stands for in each environment; null if that is
 * only known when the run starts: parameters, ${env:…}, expressions, variables the
 * project does not have.
 */
export function connectionPerEnvironment(value: string, scope: ConnectionScope): EnvironmentConnection[] | null {
  // "$${" is an escaped "${", which no connection is named.
  if (!value.includes("${") || value.includes("$${")) return null;
  const { environments } = scope.variables;
  const rows: EnvironmentConnection[] = [];
  for (const env of environments.length > 0 ? environments : [""]) {
    const row = inEnvironment(value, env, scope);
    if (!row) return null;
    rows.push(row);
  }
  const first = rows[0];
  if (first.name !== "" && rows.every((r) => r.name === first.name)) return [{ ...first, environment: "all" }];
  return rows;
}

function inEnvironment(value: string, env: string, scope: ConnectionScope): EnvironmentConnection | null {
  let missing: string | undefined;
  let place: { file: string; line: number } | undefined;
  /** The text with its variables replaced; null if it is only known when the run starts. */
  const expand = (text: string, chain: string[]): string | null => {
    if (text.includes("{{")) return null;
    let known = true;
    const out = text.replace(reference, (_, ref: string) => {
      const [, name, fallback] = /^([^:]*)(?::-(.*))?$/s.exec(ref) ?? [];
      const variable = scope.variables.variables.find((v) => v.name === name);
      const at = variable?.environments[env] ?? variable?.project;
      if (!name || scope.params.includes(name) || chain.includes(name) || (!variable && fallback === undefined)) known = false;
      else if (at) {
        if (chain.length === 0) place ??= { file: at.file, line: at.line };
        const v = expand(at.value, [...chain, name]);
        if (v === null) known = false;
        else return v === "" && fallback !== undefined ? fallback : v;
      } else if (fallback !== undefined) return fallback;
      else missing ??= name;
      return "";
    });
    return known ? out : null;
  };
  const name = expand(value, []);
  if (name === null || name.includes("${")) return null;
  const environment = env || "all";
  if (missing) return { environment, name: "", problem: `${missing} is not defined here`, file: scope.environmentFile(env) };
  const found = scope.connections.find((c) => c.name === name);
  const fits = found && (scope.types.length === 0 || scope.types.includes(found.type));
  return { environment, name, type: found?.type, problem: !found ? "Not found" : fits ? undefined : "Type does not fit this step", ...place };
}

/** The variables that name a fitting connection in at least one environment, with the types there. */
export function connectionVariables(scope: ConnectionScope): { value: string; types: string[] }[] {
  return scope.variables.variables.flatMap((v) => {
    const value = `\${${v.name}}`;
    const types = (connectionPerEnvironment(value, scope) ?? []).flatMap((r) => (r.type && !r.problem ? [r.type] : []));
    return types.length > 0 ? [{ value, types: [...new Set(types)] }] : [];
  });
}

/** Whether a message of the check is about the connection in some environments, which the lines per environment show. */
export const shownPerEnvironment = (message: string) =>
  /^(action|transform) ".*?": (environments? "|connection ".*?" (not found|is of type)|the connection is not known: variable )/.test(message) ||
  /^variable ".*?" is not defined/.test(message);

/** A message without the step it belongs to: 'action "list": the connection …' → "The connection …". */
export function withoutStep(message: string): string {
  const text = message.replace(/^(action|transform) ".*?": /, "");
  return text.charAt(0).toUpperCase() + text.slice(1);
}
