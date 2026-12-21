import { blocksOf } from "./files";
import type { MappingOf } from "./run";
import type { RunDetail } from "./runs";
import type { Counts, LogLine } from "./runtypes";
import type { Action, RecordSchema } from "./workflow";

/** The transform that runs another pipeline as part of a pipeline: a mapping (ADR 0021). */
export const mappingType = "core.run-pipeline";

/** The name of the pipeline a mapping runs; null when none is given or it has ${…} or {{ … }}. */
export function mappedName(action: Action | undefined): string | null {
  const name = action?.type === mappingType ? action.with?.pipeline : undefined;
  return typeof name === "string" && name !== "" && !name.includes("${") && !name.includes("{{") ? name : null;
}

/** The file of the pipeline a mapping runs, among the files of the project; null if it is not found. */
export function mappedFile(action: Action | undefined, files: Iterable<string>): string | null {
  const name = mappedName(action);
  return name ? (blocksOf(files, "pipeline").find((b) => b.name === name)?.path ?? null) : null;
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
