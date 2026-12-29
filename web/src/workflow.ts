import { apiBase } from "./api";
import { APIError } from "./files";
import { validNames } from "./rules";

/** The parts of a workflow the canvas shows (model of internal/model, as JSON). */
export interface Action {
  id: string;
  type: string;
  description?: string;
  with?: Record<string, unknown>;
  timeout?: string;
  retry?: { attempts?: number; backoff?: string; strategy?: string };
  continueOnError?: boolean;
  join?: string;
  joinTimeout?: string;
  /** Repeats the action for every entry of a list (an expression, roadmap S24b). */
  forEach?: string;
  /** Entries of forEach run at the same time; 0 or missing: 1. */
  parallel?: number;
  /** Lets all entries of forEach run when one fails; missing: false, the first failed entry stops the others. */
  continueOnEntryError?: boolean;
  /** Pipelines: instances that share the incoming records (0 or missing: 1). */
  copies?: number;
  /** Pipelines: copy (default) or roundRobin, for several outgoing data links. */
  distribution?: string;
  /** Pipelines: records on the error links before the run fails (a number or ${…}; S17d). */
  maxErrors?: string;
}

export interface Link {
  from: string;
  to: string;
  when?: string;
  loop?: boolean;
  disabled?: boolean;
  /** Pipelines: data (default) or error. */
  type?: string;
}

export interface Parameter {
  name: string;
  description?: string;
  type?: string;
  default?: string;
  required?: boolean;
  enum?: string[];
}

export interface Output {
  name: string;
  description?: string;
  type?: string;
  value: string;
}

/** Workflows and pipelines are shown on the same canvas; kind tells them apart. */
export type GraphKind = "workflow" | "pipeline";

export interface Workflow {
  /** Set by graphOf: a pipeline has transforms as "actions" and data or error links. */
  kind?: GraphKind;
  name: string;
  description?: string;
  parameters?: Parameter[];
  outputs?: Output[];
  settings?: { timeout?: string; maxConcurrentRuns?: number; batchSize?: number; bufferSize?: number; strict?: boolean; onError?: string; maxErrors?: string };
  actions?: Action[];
  links?: Link[];
  layout?: Record<string, { x: number; y: number }>;
}

/** A pipeline as returned by POST /validate (model.Pipeline). */
export interface Pipeline {
  name: string;
  description?: string;
  parameters?: Parameter[];
  transforms?: Action[];
  links?: { from: string; to: string; type?: string }[];
  settings?: { batchSize?: number; bufferSize?: number; strict?: boolean; onError?: string; maxErrors?: string };
  layout?: Record<string, { x: number; y: number }>;
}

export interface Problem {
  file: string;
  line?: number;
  column?: number;
  path?: string;
  severity: "error" | "warning";
  message: string;
  /** A secret of the local store without a value (E32c2): the row offers "Set secret…" for env. */
  secret?: { name: string; env: string };
}

export interface Validation {
  errors: number;
  warnings: number;
  problems: Problem[];
  workflow?: Workflow;
  pipeline?: Pipeline;
  /** Composite actions (ADR 0034): the head; the inner actions are in workflow (E44b1). */
  action?: CompositeAction;
  /** Pipelines: the fields around each transform, by id; missing while the file has errors in its fields or links. */
  schemas?: Record<string, TransformSchemas>;
  /** Workflows and pipelines that keep values between runs (ADR 0036), also through what they call. */
  usesState?: boolean;
}

/** A field under with: of a composite action (model.CompositeField). */
export interface CompositeField {
  type?: string;
  description?: string;
  required?: boolean;
  default?: unknown;
  enum?: unknown[];
  format?: string;
  connectionTypes?: string[];
  example?: unknown;
}

/** An output of a composite action (model.CompositeOutput). */
export interface CompositeOutput {
  type?: string;
  description?: string;
  value: string;
}

/** The head of a composite action as returned by POST /validate (model.CompositeAction). */
export interface CompositeAction {
  name: string;
  label: string;
  description?: string;
  category?: string;
  internal?: boolean;
  with?: Record<string, CompositeField>;
  /** The names under with: in the order of the file. */
  fieldNames?: string[];
  outputs?: Record<string, CompositeOutput>;
  outputNames?: string[];
  errors?: string;
  example?: string;
}

/** Types of the fields under with: and of the outputs of a composite action (model.FieldTypes, model.OutputTypes). */
export const compositeFieldTypes = ["string", "integer", "number", "boolean"];
export const compositeOutputTypes = ["string", "integer", "number", "boolean", "datetime", "list", "object", "any"];
/** Formats of a field of type string (model.FieldFormats). */
export const compositeFormats = ["connection", "secret", "text"];

/** Fields of the records on a link (record.Schema, ADR 0007). */
export interface RecordSchema {
  fields: { name: string; type?: string }[] | null;
  /** Further fields may occur, known only when the pipeline runs. */
  open?: boolean;
}

/** The schemas around a transform (pipeline.TransformSchemas). */
export interface TransformSchemas {
  /** Merged schema of the incoming records; missing for a transform without incoming links. */
  input?: RecordSchema;
  /** Records on its data links. */
  output: RecordSchema;
  /** Records on its error links. */
  errors: RecordSchema;
  /** Records on its info link (lookup data, S23b); missing without one. */
  info?: RecordSchema;
  /** A mapping (core.run-pipeline): records at core.to-result of its pipeline, before the renames of output (S56c1). */
  mapped?: RecordSchema;
  /** Records to single targets that differ from output, by target id: e.g. rows of core.pipeline-executor (S25c1). */
  targets?: Record<string, RecordSchema>;
}

/**
 * Names of fields a configuration refers to: as record.<name> in an expression, or as a
 * value of its own (e.g. a name in a list of fields).
 */
export function usedFields(value: unknown, out = new Set<string>()): Set<string> {
  if (typeof value === "string") {
    out.add(value);
    for (const m of value.matchAll(/\brecord\.([A-Za-z_]\w*)/g)) out.add(m[1]);
  } else if (Array.isArray(value)) {
    for (const v of value) usedFields(v, out);
  } else if (value && typeof value === "object") {
    for (const v of Object.values(value)) usedFields(v, out);
  }
  return out;
}

/**
 * The graph of a validated file for the canvas: a workflow as it is, a pipeline with its
 * transforms as actions and every link with its type (data if not given).
 */
export function graphOf(v: Validation | null): Workflow | undefined {
  if (v?.workflow) return { ...v.workflow, kind: "workflow" };
  if (!v?.pipeline) return undefined;
  const { transforms, links, ...rest } = v.pipeline;
  return { ...rest, kind: "pipeline", actions: transforms, links: links?.map((l) => ({ ...l, type: l.type || "data" })) };
}

/** Checks a workflow or pipeline on the server; content is the text shown in the editor (missing: the saved file). */
export async function validate(path: string, content?: string): Promise<Validation> {
  const res = await fetch(`${apiBase}/validate`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ path, content }),
  });
  if (!res.ok) {
    let msg = `${res.status} ${res.statusText}`;
    try {
      msg = ((await res.json()) as { error?: string }).error ?? msg;
    } catch {
      // body is not JSON
    }
    throw new APIError(msg, res.status);
  }
  return (await res.json()) as Validation;
}

export type LinkKind = "success" | "failure" | "always" | "expression" | "data" | "error" | "info";

/** Kind of a link by its condition; no condition means success. */
export function linkKind(when: string | undefined): LinkKind {
  if (!when || when === "success") return "success";
  if (when === "failure" || when === "always") return when;
  return "expression";
}

/** Kind of a link of a workflow (by its condition) or of a pipeline (by its type). */
export function kindOfLink(l: Link): LinkKind {
  if (l.type !== undefined) return l.type === "error" || l.type === "info" ? l.type : "data";
  return linkKind(l.when);
}

/** Size of an action card on the canvas (design/mockups/e5-canvas.html). */
export const nodeWidth = 176;
export const nodeHeight = 52;

/** Name of the list of steps in the file: actions in a workflow, transforms in a pipeline. */
export const stepsKey = (wf: Workflow) => (wf.kind === "pipeline" ? "transforms" : "actions");

/** Index of the action, transform or link a YAML path points to, e.g. "$.actions[2].with". */
export function pathIndex(path: string | undefined, list: "actions" | "transforms" | "links"): number | null {
  const m = path?.match(new RegExp(`^\\$\\.'?${list}'?\\[(\\d+)\\]`));
  return m ? Number(m[1]) : null;
}

/** Problems per action (or transform) id; problems that belong to none are not returned. */
export function problemsByAction(wf: Workflow, problems: Problem[]) {
  const byAction = new Map<string, Problem[]>();
  for (const p of problems) {
    const i = pathIndex(p.path, stepsKey(wf));
    const id = i === null ? undefined : wf.actions?.[i]?.id;
    if (id) byAction.set(id, [...(byAction.get(id) ?? []), p]);
  }
  return byAction;
}

/** Changes made on the canvas (see yamledit.WorkflowEdit). */
export interface KeyValue {
  key: string;
  /** A text; in the entries of a list also a number or true/false (E14). */
  value: string | number | boolean;
}

export interface SetField {
  id: string;
  field: string;
  value: string | number | boolean | null;
  map?: KeyValue[];
  list?: KeyValue[][];
  /** A list of texts, written as "[a, b]" (E14). */
  texts?: string[];
}

export interface WorkflowEdit {
  move?: Record<string, { x: number; y: number }>;
  delete?: string[];
  add?: { id: string; type: string }[];
  rename?: Record<string, string>;
  addLinks?: Link[];
  deleteLinks?: number[];
  /** when: success, failure, always or an expression "{{ … }}"; type (pipelines): data, error or info. */
  updateLinks?: { index: number; when?: string; loop?: boolean; disabled?: boolean; type?: string }[];
  /**
   * Changes one field of an action (properties panel); null removes the field. map sets a mapping of texts (with.params),
   * list a list of mappings, one per line (with.fields of an input transform, S46).
   */
  set?: SetField[];
  /** Changes one field of the workflow itself (name, description, settings.*). */
  setWorkflow?: { field: string; value: string | number | boolean | null }[];
  /** Changes a parameter or an output (E7c); at most one. */
  entries?: EntryEdit[];
}

/** A change of the list of parameters or outputs, or of the fields under with: of a composite action (see yamledit.EntryEdit). */
export interface EntryEdit {
  list: "parameters" | "outputs" | "with";
  op: "add" | "set" | "delete" | "move";
  index?: number;
  /** add: the name of the new entry. */
  name?: string;
  /** set: name, description, type, default, required, enum (parameters) or value (outputs). */
  field?: string;
  /** set: a text, number, true/false or a list (allowed values, connection types); null removes the field. */
  value?: string | number | boolean | (string | number | boolean)[] | null;
  /** move: -1 (up) or 1 (down). */
  by?: number;
}

/** Allowed names of parameters and outputs (like variables). */
export const entryNamePattern = /^[A-Za-z_][A-Za-z0-9_]*$/;

/** Types of parameters and outputs (model.ValueType), those of fields (ADR 0007); string is the default. */
export const valueTypes = ["string", "int", "decimal", "float", "bool", "date", "datetime", "json"];

/** What a problem belongs to: an action, a link or the workflow, and the field in the properties panel. */
export interface ProblemTarget {
  action?: string;
  link?: number;
  /** Key of the field (data-field in the panel), e.g. "with.message", "timeout", "when", "settings.timeout". */
  field?: string;
}

/** Finds the action, link or workflow field a problem refers to, from its YAML path. */
export function problemTarget(wf: Workflow, p: Problem): ProblemTarget | null {
  const path = p.path;
  if (!path) return null;
  let m = path.match(/^\$\.(?:actions|transforms)\[(\d+)\](?:\.(.*))?$/);
  if (m) {
    const action = wf.actions?.[Number(m[1])]?.id;
    if (!action) return null;
    const rest = m[2] ?? "";
    let field: string | undefined;
    if (rest === "with") field = p.message.match(/field "([^"]+)"/)?.[1]?.replace(/^/, "with.");
    else if (rest.startsWith("with.")) field = rest.split(".").slice(0, 2).join(".");
    else if (rest === "retry.strategy") field = "retry.strategy";
    else if (rest.startsWith("retry")) field = "retry";
    else if (rest) field = rest.split(".")[0];
    return { action, field };
  }
  m = path.match(/^\$\.links\[(\d+)\](?:\.(\w+))?/);
  if (m) {
    const field = m[2] === "from" || m[2] === "to" ? undefined : m[2];
    return { link: Number(m[1]), field };
  }
  // A field of a parameter or output: the key of its field in the panel, e.g. "parameters[1].default".
  m = path.match(/^\$\.(parameters|outputs)\[(\d+)\](?:\.(\w+))?/);
  if (m) return { field: `${m[1]}[${m[2]}].${m[3] ?? p.message.match(/missing required field "(\w+)"/)?.[1] ?? "name"}` };
  m = path.match(/^\$\.(name|description|settings\.\w+|parameters|outputs)/);
  if (m) return { field: m[1] };
  return {};
}

/** Allowed action ids (as checked by the server). */
export const idPattern = validNames.step;

/** A new id for an action of the given type: its name and the lowest free number, e.g. "log-1". */
export function newActionId(wf: Workflow, type: string): string {
  const name = type.slice(type.lastIndexOf(".") + 1);
  const used = new Set((wf.actions ?? []).map((a) => a.id));
  for (let i = 1; ; i++) {
    if (!used.has(`${name}-${i}`)) return `${name}-${i}`;
  }
}

/**
 * Whether a new link from → to would close a cycle, i.e. "to" already leads to "from"
 * over links that are neither loop links nor disabled. Such a link is a link back to an
 * earlier action and is created with loop: true (decision for mockup E6b).
 */
export function closesCycle(wf: Workflow, from: string, to: string): boolean {
  const next = new Map<string, string[]>();
  for (const l of wf.links ?? []) {
    if (!l.loop && !l.disabled) next.set(l.from, [...(next.get(l.from) ?? []), l.to]);
  }
  const seen = new Set<string>();
  const stack = [to];
  while (stack.length > 0) {
    const id = stack.pop()!;
    if (id === from) return true;
    if (seen.has(id)) continue;
    seen.add(id);
    stack.push(...(next.get(id) ?? []));
  }
  return false;
}

/** Changes made on the canvas of a pipeline (see yamledit.PipelineEdit). */
export interface PipelineEdit {
  move?: Record<string, { x: number; y: number }>;
  delete?: string[];
  add?: { id: string; type: string }[];
  rename?: Record<string, string>;
  addLinks?: { from: string; to: string; type?: string }[];
  deleteLinks?: number[];
  updateLinks?: { index: number; type: string }[];
  /** copies, distribution, maxErrors or with.<name>; null removes the field. */
  set?: SetField[];
  /** name, description or settings.*. */
  setPipeline?: { field: string; value: string | number | boolean | null }[];
  /** Changes a parameter (E7c). */
  entries?: EntryEdit[];
}

/**
 * Translates an edit of the canvas into one of a pipeline: links carry their type
 * (data links are written without it), and fields of the graph are fields of the pipeline.
 */
export function pipelineEdit(edit: WorkflowEdit): PipelineEdit {
  const { addLinks, updateLinks, setWorkflow, ...rest } = edit;
  return {
    ...rest,
    addLinks: addLinks?.map((l) => ({ from: l.from, to: l.to, ...(l.type === "error" || l.type === "info" ? { type: l.type } : {}) })),
    updateLinks: updateLinks?.flatMap((u) => (u.type ? [{ index: u.index, type: u.type }] : [])),
    setPipeline: setWorkflow,
  };
}

/** Applies an edit to the text on the server and returns the new text (not saved). */
/** The endpoint that edits a file on the canvas: composite actions (E44b1) have their own. */
const editURL = (path: string, kind: GraphKind) =>
  `${apiBase}/${kind === "pipeline" ? "pipelines" : path.endsWith(".action.yaml") ? "actions" : "workflows"}/edit`;

export async function editWorkflow(path: string, content: string, edit: WorkflowEdit, kind: GraphKind = "workflow"): Promise<string> {
  const payload = kind === "pipeline" ? pipelineEdit(edit) : edit;
  const res = await fetch(editURL(path, kind), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ path, content, ...payload }),
  });
  const body = (await res.json()) as { content?: string; error?: string };
  if (!res.ok) throw new APIError(body.error ?? `${res.status} ${res.statusText}`, res.status);
  return body.content ?? content;
}

/** Copied actions or transforms (POST /copy, E16): YAML text for the clipboard. */
export interface Clip {
  text: string;
  steps: number;
  links: number;
  /** Links to actions or transforms that were not copied. */
  omitted: number;
}

/** What was pasted (yamledit.Pasted). */
export interface Pasted {
  ids: string[];
  links: number;
  renamed?: Record<string, string>;
  /** Expressions (workflows) or targets (pipelines) that now name a renamed step. */
  references: number;
}

/** Copies actions or transforms with the links between them (E16). */
export async function copySteps(path: string, content: string, ids: string[]): Promise<Clip> {
  const res = await fetch(`${apiBase}/copy`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ path, content, ids }),
  });
  const body = (await res.json()) as Clip & { error?: string };
  if (!res.ok) throw new APIError(body.error ?? `${res.status} ${res.statusText}`, res.status);
  return body;
}

/** Pastes copied text into the text of a workflow or pipeline (not saved). */
export async function pasteSteps(
  path: string,
  content: string,
  paste: { text: string; at?: { x: number; y: number } },
  kind: GraphKind,
): Promise<{ content: string; pasted: Pasted }> {
  const res = await fetch(editURL(path, kind), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ path, content, paste }),
  });
  const body = (await res.json()) as { content?: string; pasted?: Pasted; error?: string };
  if (!res.ok) throw new APIError(body.error ?? `${res.status} ${res.statusText}`, res.status);
  return { content: body.content ?? content, pasted: body.pasted ?? { ids: [], links: 0, references: 0 } };
}

/** Text that may hold actions or transforms: checked before it is sent to the server. */
export function clipKind(text: string): GraphKind | null {
  if (/^actions:/m.test(text)) return "workflow";
  if (/^transforms:/m.test(text)) return "pipeline";
  return null;
}

/** A field proposed by "Detect fields" (POST /pipelines/fields, S46). */
export interface DetectedField {
  name: string;
  /** Column, key or path in the input of a listed field with another name (ADR 0025). */
  from?: string;
  type: string;
  format?: string;
  /** The first values read, as text ("" for an empty value). */
  values: string[];
  note?: string;
  warning?: boolean;
  /** With fields in the configuration: listed, new or missing. */
  state?: "listed" | "new" | "missing";
  selected: boolean;
}

export interface Detection {
  source: { name: string; value: string }[];
  rows: number;
  complete: boolean;
  environment?: string;
  variables?: boolean;
  fields: DetectedField[];
}

/** The input could not be read: the message and the folder relative paths refer to. */
export class DetectError extends Error {
  constructor(
    message: string,
    readonly baseDir?: string,
  ) {
    super(message);
  }
}

/** Proposes the fields of an input transform from the text shown in the editor (saved or not). */
export async function detectFields(path: string, content: string, transform: string): Promise<Detection> {
  const res = await fetch(`${apiBase}/pipelines/fields`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ path, content, transform }),
  });
  const body = (await res.json()) as Detection & { error?: string; baseDir?: string };
  if (!res.ok) throw new DetectError(body.error ?? `${res.status} ${res.statusText}`, body.baseDir);
  return body;
}

/** The entries of "fields:" for the selected fields: text needs no type, other types no empty format. */
export function fieldsList(fields: { name: string; from?: string; type: string; format?: string }[]): KeyValue[][] {
  return fields.map((f) => [
    { key: "name", value: f.name },
    ...(f.from ? [{ key: "from", value: f.from }] : []),
    ...(f.type && f.type !== "string" ? [{ key: "type", value: f.type }] : []),
    ...(f.format ? [{ key: "format", value: f.format }] : []),
  ]);
}

/**
 * Why a type cannot go between two steps (mockup E22), or null if it can: core.start and
 * pipeline inputs take no input, pipeline outputs pass nothing on.
 */
export function cannotInsert(kind: GraphKind, type: string, category: string | undefined): string | null {
  if (kind === "workflow") return type === "core.start" ? `${type} has no input – it cannot go between two steps` : null;
  if (category === "input") return `${type} has no input – it cannot go between two steps`;
  if (category === "output") return `${type} has no output – it cannot go between two steps`;
  return null;
}

/**
 * The edit that splits link index with the new step id (mockup E22): what belongs to the
 * source (the condition of a workflow link, an error link) stays on the first link, what
 * belongs to the target (an info link, a loop back to it) on the second.
 */
export function splitLink(wf: Workflow, index: number, id: string): Pick<WorkflowEdit, "deleteLinks" | "addLinks"> {
  const l = wf.links![index];
  if (wf.kind === "pipeline") {
    const first: Link = { from: l.from, to: id, type: l.type === "error" ? "error" : "data" };
    const second: Link = { from: id, to: l.to, type: l.type === "info" ? "info" : "data" };
    return { deleteLinks: [index], addLinks: [first, second] };
  }
  const first: Link = { from: l.from, to: id, ...(l.when ? { when: l.when } : {}), ...(l.disabled ? { disabled: true } : {}) };
  const second: Link = { from: id, to: l.to, ...(l.loop ? { loop: true } : {}) };
  return { deleteLinks: [index], addLinks: [first, second] };
}

/** What stays where after splitting a link, for the hints of mockup E22; null for a plain link. */
export function splitNote(wf: Workflow, l: Link, id: string): string | null {
  const kind = kindOfLink(l);
  if (kind === "error") return `the error link stays on ${l.from} → ${id}`;
  if (kind === "info") return `the info link stays on ${id} → ${l.to}`;
  if (kind === "failure") return `On failure stays on ${l.from} → ${id}`;
  if (kind === "always") return `Always stays on ${l.from} → ${id}`;
  if (kind === "expression") return `the condition stays on ${l.from} → ${id}`;
  return wf.kind === "pipeline" || !l.loop ? null : `the loop stays on ${id} → ${l.to}`;
}
