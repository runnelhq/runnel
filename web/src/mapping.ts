import { createContext, useEffect, useState } from "react";
import { blocksOf, useProjectFiles } from "./files";
import { getJSON } from "./stepdata";
import type { MappingOf } from "./run";
import type { RunDetail } from "./runs";
import type { Counts, LogLine } from "./runtypes";
import type { Action, RecordSchema, SetField, Workflow, WorkflowEdit } from "./workflow";
import { executorOutputs } from "./rules";

/** The transform that runs another pipeline as part of a pipeline: a mapping (ADR 0021). */
export const mappingType = "core.run-pipeline";

/** The transform that runs another pipeline once per record: the pipeline executor (ADR 0021, section 4). */
export const executorType = "core.pipeline-executor";

/** The transform that runs a workflow of the project once per record or group: the workflow executor (ADR 0021, S25e). */
export const workflowExecutorType = "core.workflow-executor";

/** Whether transforms of type are an executor: of a pipeline or of a workflow. */
export const isExecutor = (type: string | undefined) => type === executorType || type === workflowExecutorType;

/** Whether transforms of type run a pipeline of the project: a mapping or an executor. */
export const runsPipeline = (type: string | undefined) => type === mappingType || type === executorType;

/** The transform of a pipeline that receives the records of its caller. */
export const fromResultType = "core.from-result";

/** What transforms of type run: the workflow of a workflow executor, else a pipeline. */
export const mappedKind = (type: string | undefined): "pipeline" | "workflow" => (type === workflowExecutorType ? "workflow" : "pipeline");

/**
 * The name of the pipeline a mapping or executor runs, or of the workflow of a workflow executor; null when none is
 * given or it has ${…} or {{ … }}.
 */
export function mappedName(action: Action | undefined): string | null {
  const name = runsPipeline(action?.type) || action?.type === workflowExecutorType ? action!.with?.[mappedKind(action!.type)] : undefined;
  return typeof name === "string" && name !== "" && !name.includes("${") && !name.includes("{{") ? name : null;
}

/** The file of the pipeline or workflow a mapping or executor runs, among the files of the project; null if it is not found. */
export function mappedFile(action: Action | undefined, files: Iterable<string>): string | null {
  const name = mappedName(action);
  return name ? (blocksOf(files, mappedKind(action?.type)).find((b) => b.name === name)?.path ?? null) : null;
}

/** The entries of input or output of a mapping: name → as. */
export function renamesOf(value: unknown): { name: string; as: string }[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap((v) => {
    const o = v !== null && typeof v === "object" ? (v as Record<string, unknown>) : {};
    return typeof o.name === "string" && typeof o.as === "string" ? [{ name: o.name, as: o.as }] : [];
  });
}

/**
 * Where each outgoing field of a mapping comes from (mockup S56b, "Outgoing fields"):
 * "city of clean-city" for a field renamed under output, "from clean-city" for one that
 * the pipeline adds, nothing for one that passes through.
 */
export function outgoingOrigins(
  output: RecordSchema,
  input: RecordSchema | undefined,
  renames: { name: string; as: string }[],
  pipeline: string,
): Map<string, string> {
  const incoming = new Set((input?.fields ?? []).map((f) => f.name));
  const from = new Map(renames.map((r) => [r.as, r.name]));
  const out = new Map<string, string>();
  for (const f of output.fields ?? []) {
    const renamed = from.get(f.name);
    if (renamed !== undefined) out.set(f.name, `${renamed} of ${pipeline}`);
    else if (!incoming.has(f.name)) out.set(f.name, `from ${pipeline}`);
  }
  return out;
}

/**
 * The run of the pipeline of a mapping as a run of its own (mockup S56b, state inner): the transforms with their
 * status and counts, the records over its links and the lines of its log, under the ids of its transforms. Null
 * when the transform has no run of a pipeline.
 */
export function mappingRunDetail(outer: RunDetail, action: string): RunDetail | null {
  const m = outer.actions.find((a) => a.id === action)?.mapping;
  if (!m) return null;
  // The lines of the pipeline in the log of the transform: "<pipeline>/<transform>: …" and those of the pipeline itself.
  const prefix = `${m.pipeline}/`;
  const own = `pipeline "${m.pipeline}" `;
  const log: LogLine[] = [];
  for (const l of outer.log) {
    if (l.actionId !== action) continue;
    const sep = l.message.startsWith(prefix) ? l.message.indexOf(": ", prefix.length) : -1;
    if (sep > 0) log.push({ ...l, actionId: l.message.slice(prefix.length, sep), message: l.message.slice(sep + 2) });
    else if (l.message.startsWith(own)) log.push({ ...l, actionId: undefined });
  }
  return {
    id: m.runId,
    path: outer.path,
    kind: "pipeline",
    name: m.pipeline,
    environment: outer.environment,
    status: m.status,
    startedAt: log[0]?.time ?? outer.startedAt,
    durationMs: m.durationMs,
    linkRows: m.linkRows,
    actions: m.transforms.map((t) => ({ id: t.id, type: t.type, status: t.status, durationMs: t.durationMs, error: t.error, runs: 1, counts: t.counts })),
    log,
  };
}

/** "4 → 4", or "4" for a transform that read nothing (a source such as core.from-result). */
export function countsArrow(c: Counts): string {
  return c.read === 0 ? String(c.written) : `${c.read} → ${c.written}`;
}

/** The panel of a mapping opens its pipeline with the run of the mapping by an event of the window (mockup S56b, state inner). */
export const openMappingRunEvent = "runnel:open-mapping-run";

export function openMappingRun(path: string, mapping: MappingOf) {
  window.dispatchEvent(new CustomEvent(openMappingRunEvent, { detail: { path, mapping } }));
}

/** A mapping that runs a pipeline (GET /pipelines/callers, S56c3). */
export interface MappingCaller {
  /** The file of the calling pipeline, its name and the id and type of the mapping or executor in it. */
  path: string;
  name: string;
  transform: string;
  type?: string;
  /** The incoming fields of the mapping before its renames; missing when they are not known. */
  fields?: RecordSchema;
  input: { name: string; as: string }[];
}

/**
 * The mappings that run the pipeline file path, again after each change of the files of the project; null while
 * they load or when they cannot be loaded (the panel then shows no callers).
 */
export function useCallers(path: string | undefined, enabled = true): MappingCaller[] | null {
  const files = useProjectFiles();
  const [callers, setCallers] = useState<{ path: string; list: MappingCaller[] } | null>(null);
  useEffect(() => {
    if (!path || !enabled) return;
    let live = true;
    getJSON<{ callers: MappingCaller[] }>(`/pipelines/callers?path=${encodeURIComponent(path)}`).then(
      (r) => live && setCallers({ path, list: r.callers ?? [] }),
      () => live && setCallers(null),
    );
    return () => void (live = false);
  }, [path, enabled, files]);
  return callers && callers.path === path ? callers.list : null;
}

/**
 * The fields a mapping passes into its pipeline (mockup S56b, state open): the incoming fields with the names of
 * input in their place, as core.run-pipeline renames them; a renamed field is noted with its name at the caller.
 */
export function callerFields(c: MappingCaller): { schema: RecordSchema; notes: Map<string, string> } | null {
  if (!c.fields) return null;
  const to = new Map(c.input.map((r) => [r.name, r.as]));
  const targets = new Set(c.input.map((r) => r.as));
  const notes = new Map<string, string>();
  const fields: { name: string; type?: string }[] = [];
  for (const f of c.fields.fields ?? []) {
    const as = to.get(f.name);
    if (as !== undefined) {
      to.delete(f.name);
      fields.push({ ...f, name: as });
      notes.set(as, `${f.name}, renamed`);
    } else if (!targets.has(f.name)) fields.push(f);
  }
  // A field that is not known before the run can still come with an open schema.
  if (c.fields.open) {
    for (const [name, as] of to) {
      if (!fields.some((f) => f.name === as)) fields.push({ name: as });
      notes.set(as, `${name}, renamed`);
    }
  }
  return { schema: { fields, open: c.fields.open }, notes };
}

/** Where a pipeline was opened from: the file of the calling pipeline and the id of the mapping (mockup S56b, state open). */
export interface MappingOrigin {
  path: string;
  action: string;
}

/** The file the canvas shows, so that a mapping on it can open its pipeline with where it came from. */
export const CanvasFile = createContext<string | null>(null);

/**
 * Which parts of a mapping the panel of a transform shows: those of core.run-pipeline, of an executor (runs) or of
 * core.from-result.
 */
export function mappingParts(pipeline: boolean, type: string) {
  return {
    mapping: pipeline && type === mappingType,
    runs: pipeline && (runsPipeline(type) || type === workflowExecutorType),
    fromResult: pipeline && type === fromResultType,
  };
}

/**
 * Fields of a mapping or executor not shown under Configuration (mockup S56b): the renames and outputs have sections
 * of their own, groupSize and groupField show only with their kind of group.
 */
export function ownSection(action: Action, pipeline: boolean, field: string): boolean {
  if (!pipeline) return false;
  if (runsPipeline(action.type) && (field === "input" || field === "output")) return true;
  if (!isExecutor(action.type)) return false;
  const group = action.with?.groupBy;
  return (namedOutputs(action.type) as string[]).includes(field) || (field === "groupSize" && group !== "size") || (field === "groupField" && group !== "field");
}

/**
 * The outputs of an executor (mockup S56b, state executor): results names the target of a record per run, rows that
 * of the records from core.to-result of a pipeline, outputs that of the outputs of a workflow; every other data link
 * is main.
 */
export type ExecutorOutput = "rows" | "outputs" | "results" | "main";

/** The outputs of an executor of type that name a target, in the order of the mockup. */
export function namedOutputs(type: string | undefined): Exclude<ExecutorOutput, "main">[] {
  return executorOutputs[type ?? ""] ?? executorOutputs[executorType];
}

/** The output of the link from an executor to the transform to; null when from is no executor. */
export function executorOutput(from: Action | undefined, to: string): ExecutorOutput | null {
  if (!from || !isExecutor(from.type)) return null;
  return namedOutputs(from.type).find((o) => from.with?.[o] === to) ?? "main";
}

/**
 * What choosing output on the link index from an executor changes (mockup S56b, state exlink): the output names its
 * target, the other outputs no longer do (that link becomes main); main removes them where they named it. An error
 * link becomes a data link.
 */
export function outputEdit(workflow: Workflow, index: number, output: ExecutorOutput): WorkflowEdit | null {
  const l = workflow.links?.[index];
  const from = workflow.actions?.find((a) => a.id === l?.from);
  if (!l || !from || !isExecutor(from.type)) return null;
  // The outputs that no longer name the target first, then the one that does.
  const set: SetField[] = [];
  for (const o of namedOutputs(from.type)) {
    if (o !== output && from.with?.[o] === l.to) set.push({ id: from.id, field: `with.${o}`, value: null });
  }
  if (output !== "main" && from.with?.[output] !== l.to) set.push({ id: from.id, field: `with.${output}`, value: l.to });
  const updateLinks = l.type === "error" || l.type === "info" ? [{ index, type: "data" }] : [];
  return set.length > 0 || updateLinks.length > 0 ? { set, updateLinks } : null;
}

/** The mapping id in the file path as the origin of its pipeline; null without a file. */
export function originOf(path: string | undefined, action: string): MappingOrigin | null {
  return path ? { path, action } : null;
}

/** Opening the pipeline of a mapping from it (the node, its panel, F12, the menu) tells the tab where it came from. */
export const openMappedEvent = "runnel:open-mapped";

export function openMapped(file: string, origin: MappingOrigin | null) {
  // A workflow (of a workflow executor) is not opened from a mapping: it gets no origin.
  const from = file.endsWith(".pipeline.yaml") ? origin : null;
  window.dispatchEvent(new CustomEvent(openMappedEvent, { detail: { path: file, origin: from } }));
}

/** Opens a pipeline with a transform selected, e.g. the mapping a pipeline was opened from. */
export const openStepEvent = "runnel:open-step";

export function openStep(path: string, id: string) {
  window.dispatchEvent(new CustomEvent(openStepEvent, { detail: { path, id } }));
}
