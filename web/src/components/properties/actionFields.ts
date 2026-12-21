import type { ReactNode } from "react";
import { setType } from "../../expressions";
import { isJoinMode, joinName } from "../../join";
import type { Action, Problem, TransformSchemas, Workflow } from "../../workflow";
import type { ScriptContext } from "../ScriptInput";

/**
 * The problems of an action by field: at(field, name) returns those at the field (and, with name, those about it
 * on with), and remembers them as used; the rest is listed at the top.
 */
export function problemsAt(own: Problem[], base: string) {
  const used = new Set<Problem>();
  const at = (field: string, name?: string) => {
    const found = own.filter(
      (p) =>
        p.path === `${base}.${field}` ||
        p.path?.startsWith(`${base}.${field}.`) ||
        p.path?.startsWith(`${base}.${field}[`) ||
        (name !== undefined &&
          p.path === `${base}.with` &&
          // e.g. 'field "x" …' or, for code (core.script), 'script, line 2: syntax error: …'
          (p.message.includes(`field "${name}"`) || p.message.includes(`): ${name}, line `))),
    );
    found.forEach((p) => used.add(p));
    return found;
  };
  return { at, used };
}

/** What lists of fields of a transform can offer: the incoming fields, those of the lookup data, sources and targets. */
export function listEnvOf(workflow: Workflow, action: Action, schemas?: Record<string, TransformSchemas>) {
  const links = (workflow.links ?? []).filter((l) => !l.disabled);
  return {
    fields: schemas?.[action.id]?.input?.fields ?? null,
    // A field of core.calculate can use the fields calculated before it, a value of core.set the values above it.
    sequential: action.type === "core.calculate" ? ("record" as const) : action.type === setType ? ("values" as const) : undefined,
    infoFields: schemas?.[action.id]?.info?.fields ?? null,
    sources: [...new Set(links.filter((l) => l.to === action.id && l.type !== "info").map((l) => l.from))],
    targets: links.filter((l) => l.from === action.id && (l.type ?? "data") === "data").map((l) => l.to),
  };
}

/**
 * Fields of transforms that are evaluated once per run, before the first record (S79): the path of the
 * outputs and the values of core.constant. They know no record, so their expressions do not offer it (E33).
 */
const oncePerRun: Record<string, string> = {
  "csv.output": "path",
  "excel.output": "path",
  "json.output": "path",
  "xml.output": "path",
  "core.constant": "fields",
};

/** Whether the field name of a transform of the given type is evaluated once per run, without a record. */
export function isOncePerRun(type: string, name: string): boolean {
  return oncePerRun[type] === name;
}

/** The code of core.script is JavaScript (S73c): script, and in pipelines also init and end. */
export function scriptContext(action: Action, pipeline: boolean, name: string, fields: ScriptContext["fields"]): ScriptContext | undefined {
  if (action.type !== "core.script" || name === "file") return undefined;
  const params = action.with?.params;
  return {
    record: pipeline && name === "script",
    fields,
    params: params && typeof params === "object" && !Array.isArray(params) ? Object.keys(params) : [],
  };
}

/** The summary of the section "Execution": the settings that differ from the defaults. */
export function executionSummary(action: Action, pipeline: boolean): string {
  if (pipeline) return `copies ${action.copies || 1} · ${action.distribution || "copy"}` + (action.maxErrors ? ` · max errors ${action.maxErrors}` : "");
  return [
    action.timeout && "timeout",
    action.retry?.attempts && action.retry.attempts > 1 && `retry ${action.retry.attempts}×`,
    action.continueOnError && "continue on error",
    action.join && `join ${isJoinMode(action.join) ? joinName[action.join] : action.join}`,
  ]
    .filter(Boolean)
    .join(" · ");
}

/** Adds a value the choices do not know (e.g. a misspelt join) as is, so that it shows and stays. */
export function withRaw(options: [string, ReactNode][], value: string | undefined): [string, ReactNode][] {
  return value && !options.some(([v]) => v === value) ? [...options, [value, value]] : options;
}
