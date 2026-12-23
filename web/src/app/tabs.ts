import { blockName, kindOf, type Entry } from "../files";
import { missingIn, type VariablesInfo } from "../reference";

/** The tab that becomes active when the tabs in gone close: the next one that stays open, else the one before. */
export function nextActive(tabs: string[], gone: Set<string>, active: string | null): string | null {
  if (!active || !gone.has(active)) return active;
  const i = tabs.indexOf(active);
  return tabs.slice(i + 1).find((p) => !gone.has(p)) ?? tabs.slice(0, i).reverse().find((p) => !gone.has(p)) ?? null;
}

/**
 * What to load again for the rest of the editor when a file has no unsaved changes any more:
 * the project with its variables, only the variables, the tree (it brings the project along;
 * the explorer shows the type of connections and the state of plugins) and the
 * catalog (the palette shows the head of composite actions). changed: the file had unsaved
 * changes before; a file only opened needs neither tree nor catalog. The server reads triggers again
 * only at intervals, so the tree would not show a new type yet.
 */
export function reloadAfterSave(path: string, changed: boolean): { project: boolean; tree: boolean; vars: boolean; catalog: boolean } {
  const kind = kindOf(path);
  const project = kind === "project" || kind === "environment";
  const tree = changed && (kind === "connection" || kind === "plugin" || kind === "action");
  return { project, tree, vars: !project && !tree, catalog: changed && kind === "action" };
}

/** The paths of all files of the tree. */
export function filesOf(tree: Entry | null): Set<string> {
  const out = new Set<string>();
  const walk = (e: Entry) => {
    if (e.type === "file") out.add(e.path);
    e.children?.forEach(walk);
  };
  if (tree) walk(tree);
  return out;
}

/**
 * Variables used but not set: a badge in the file bar of environments and project.yaml, which also counts the
 * missing values of secrets (mockup S39f).
 */
export function variableWarning(variables: VariablesInfo | null, path: string, secretsMissing: number): { count: number; text: string } | null {
  if (!variables) return null;
  const envs = path === "project.yaml" ? (variables.environments ?? []) : kindOf(path) === "environment" ? [blockName(path)] : [];
  const missing = variables.variables.filter((v) => envs.some((e) => missingIn(v, e)));
  const secrets = path === "project.yaml" ? secretsMissing : 0;
  if (missing.length + secrets === 0) return null;
  const text = missing
    .map((v) => `⚠ ${v.name} is used, but not set for ${envs.filter((e) => missingIn(v, e)).join(", ")} (${v.uses.filter((u) => !u.parameter).map((u) => `${u.file}:${u.line}`).join(", ")})`)
    .concat(secrets > 0 ? [`⚠ ${secrets === 1 ? "1 value" : `${secrets} values`} of secrets missing (section Secrets)`] : [])
    .join("\n");
  return { count: missing.length + secrets, text };
}
