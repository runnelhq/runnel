import { tileColor, useCatalog, type Schema } from "../../catalog";
import { blockLabel, blocksOf, useProjectFiles } from "../../files";
import { useState, type ReactNode } from "react";
import {
  callerFields,
  countsArrow,
  isExecutor,
  mappingType,
  openMapped,
  openMappingRun,
  openStep,
  outgoingOrigins,
  renamesOf,
  useCallers,
  type MappingCaller,
  type MappingOrigin,
} from "../../mapping";
import { plural } from "../../stepdata";
import type { Action, KeyValue, Problem, TransformSchemas } from "../../workflow";
import { ListField, type ListContext } from "../ListField";
import type { RunView } from "../../run";
import { ActionIcon, ExternalIcon } from "../Icons";
import { Field, inputClass, Section, Segmented } from "./controls";
import { FieldList, NoFields } from "./FieldList";
import { splitProblems } from "./fieldModel";
import type { FieldValue } from "./types";

/**
 * The pipeline of a mapping or executor, or the workflow of a workflow executor (mockup S56b): a choice of the
 * pipelines or workflows of the project by name (ADR 0032) and "Open"; a name that is not found stays as it is.
 */
export function BlockPick(props: {
  kind: "pipeline" | "workflow";
  value: unknown;
  schema: Schema;
  problems: Problem[];
  from: MappingOrigin | null;
  onChange: (v: FieldValue) => void;
}) {
  const { kind } = props;
  const files = useProjectFiles();
  const blocks = blocksOf(files, kind);
  const name = typeof props.value === "string" ? props.value : "";
  const file = blocks.find((b) => b.name === name)?.path;
  return (
    <Field label={kind === "pipeline" ? "Pipeline" : "Workflow"} fieldKey={`with.${kind}`} required help={props.schema.description} problems={props.problems}>
      {(f) => (
        <div className="flex gap-1.5">
          <select
            id={f.id}
            value={name}
            aria-invalid={f.invalid}
            onChange={(e) => e.target.value && props.onChange(e.target.value)}
            className={inputClass(f.invalid, true) + " min-w-0 cursor-pointer font-mono"}
          >
            {!name && <option value="">Choose a {kind}</option>}
            {name && !file && <option value={name}>{name} (not found)</option>}
            {blocks.map((b) => (
              <option key={b.path} value={b.name}>
                {blockLabel(b.name, b.path)}
              </option>
            ))}
          </select>
          {file && (
            <button
              type="button"
              title={`Open ${name} (double-click on the transform)`}
              onClick={() => openMapped(file, kind === "pipeline" ? props.from : null)}
              className="inline-flex h-7.5 shrink-0 cursor-pointer items-center gap-1 rounded-md border border-input bg-background px-2 text-2xs font-medium hover:bg-muted"
            >
              <ExternalIcon width={12} height={12} />
              Open
            </button>
          )}
        </div>
      )}
    </Field>
  );
}

/** The kinds of groups of an executor (mockup S56b, state executor). */
const groupKinds: [string, string][] = [
  ["none", "Each record"],
  ["size", "By size"],
  ["field", "By field"],
];

/**
 * A field of a mapping or executor with a control of its own (mockup S56b): the pipeline or workflow as a choice, the
 * group of an executor as a switch; null for the other fields.
 */
export function mappingControl(p: {
  name: string;
  schema: Schema;
  action: Action;
  at: (field: string, name?: string) => Problem[];
  set: (field: string) => (v: FieldValue) => void;
  from: MappingOrigin | null;
}): ReactNode | null {
  if (p.name === "pipeline" || p.name === "workflow") {
    const at = `with.${p.name}`;
    return <BlockPick key={p.name} kind={p.name} value={p.action.with?.[p.name]} schema={p.schema} problems={p.at(at, p.name)} from={p.from} onChange={p.set(at)} />;
  }
  if (p.name !== "groupBy" || !isExecutor(p.action.type)) return null;
  const value = typeof p.action.with?.groupBy === "string" ? p.action.with.groupBy : "none";
  return (
    <Field key={p.name} label="Group" fieldKey="with.groupBy" keyLabel="groupBy" help={p.schema.description} problems={p.at("with.groupBy", "groupBy")}>
      {() => <Segmented label="Group" value={value} options={groupKinds} onChange={(v) => p.set("with.groupBy")(v === "none" ? null : v)} />}
    </Field>
  );
}

/**
 * The renames of a mapping on one side (mockup S56b): "Fields in" with the names in the
 * pipeline, "Fields out" with the names here; the fields on the left are offered.
 */
export function Renames(props: {
  side: "input" | "output";
  pipeline: string;
  schema: Schema;
  value: unknown;
  problems: Problem[];
  env: ListContext;
  onList: (list: KeyValue[][] | null) => void;
  onTexts: (texts: string[] | null) => void;
}) {
  const { side, pipeline } = props;
  const { entryProblems, listProblems } = splitProblems(props.problems, side);
  const n = renamesOf(props.value).length;
  const columns = side === "input" ? { name: "Field here", as: `Name in ${pipeline}` } : { name: `Field from ${pipeline}`, as: "Name here" };
  return (
    <Section title={side === "input" ? "Fields in" : "Fields out"} summary={n > 0 ? `${n} renamed` : "as they are"}>
      <Field
        label={side === "input" ? "Renamed for the pipeline" : "Renamed after the pipeline"}
        fieldKey={`with.${side}`}
        help={side === "input" ? "Only renames; the other fields go in as they are" : "Only renames; the other fields come back as they are"}
        problems={listProblems}
      >
        {(p) => (
          <ListField
            name={side}
            labelId={p.labelId}
            schema={props.schema}
            value={props.value}
            env={props.env}
            problems={entryProblems}
            columns={columns}
            arrow
            addLabel="Rename a field"
            onList={props.onList}
            onTexts={props.onTexts}
          />
        )}
      </Field>
    </Section>
  );
}

/** The fields a mapping passes on, with where they come from (mockup S56b). */
export function OutgoingFields(props: { schemas?: TransformSchemas; output: unknown; pipeline: string }) {
  const s = props.schemas;
  return (
    <Section title="Outgoing fields" summary={s ? `after ${props.pipeline}` : undefined}>
      {s ? (
        <div data-testid="outgoing-fields">
          <FieldList schema={s.output} notes={outgoingOrigins(s.output, s.input, renamesOf(props.output), props.pipeline)} />
          <p className="mx-4 mt-0 mb-3 text-2xs text-muted-foreground">
            The fields at core.to-result of {props.pipeline}, with the names here. They are checked through the pipeline: a field missing inside is reported at
            this transform.
          </p>
        </div>
      ) : (
        <NoFields />
      )}
    </Section>
  );
}

/** The sections of a mapping or executor after its configuration (mockup S56b): fields in and out, outgoing fields of a mapping. */
export function MappingParts(props: {
  /** Whether the outgoing fields come from the pipeline (a mapping); an executor passes the records on unchanged. */
  outgoing: boolean;
  /** The outputs of an executor, before its renames (mockup S56b, state executor). */
  outputs?: ReactNode;
  with?: Record<string, unknown>;
  schema?: Schema;
  schemas?: TransformSchemas;
  env: ListContext;
  at: (field: string, name?: string) => Problem[];
  onSetList?: (field: string, list: KeyValue[][] | null) => void;
  onSetTexts?: (field: string, texts: string[] | null) => void;
}) {
  const name = typeof props.with?.pipeline === "string" && props.with.pipeline !== "" ? props.with.pipeline : "the pipeline";
  const side = (s: "input" | "output") => {
    const schema = props.schema?.properties?.[s];
    if (!schema || !props.onSetList || !props.onSetTexts) return null;
    // Fields out are those at core.to-result of the pipeline, not the incoming ones.
    const env = s === "output" ? { ...props.env, fields: props.schemas?.mapped?.fields ?? null } : props.env;
    return (
      <Renames
        side={s}
        pipeline={name}
        schema={schema}
        value={props.with?.[s]}
        problems={props.at(`with.${s}`, s)}
        env={env}
        onList={(l) => props.onSetList!(`with.${s}`, l)}
        onTexts={(t) => props.onSetTexts!(`with.${s}`, t)}
      />
    );
  };
  return (
    <>
      {props.outputs}
      {side("input")}
      {side("output")}
      {props.outgoing && <OutgoingFields schemas={props.schemas} output={props.with?.output} pipeline={name} />}
    </>
  );
}

/**
 * The transforms of the pipeline of a mapping in the last run, with their counts (mockup S56b, state run), and "Open
 * <pipeline> with these counts".
 */
export function InsideMapping(props: { run?: RunView | null; id: string; path?: string }) {
  const catalog = useCatalog("pipeline");
  const files = useProjectFiles();
  const m = props.run?.actions[props.id]?.mapping;
  if (!m || !props.run) return null;
  const file = blocksOf(files, "pipeline").find((b) => b.name === m.pipeline)?.path;
  const outer = props.run.history?.mapping ? null : props.run.id;
  return (
    <Section title={`Inside ${m.pipeline}`} summary="read → written">
      <div data-testid="inside-mapping" className="mx-4 mt-0 mb-3 rounded-md border border-border text-xs">
        {m.transforms.map((t) => {
          const d = catalog.get(t.type);
          return (
            <div key={t.id} role="row" className="flex h-7.5 items-center gap-2 border-b border-border px-2.5">
              <span
                className="grid size-5 shrink-0 place-items-center rounded-sm"
                style={d ? { background: tileColor(d), color: "var(--rn-tiefe-0)" } : { background: "var(--rn-tiefe-300)", color: "var(--rn-tiefe-800)" }}
              >
                <ActionIcon type={t.type} known={!!d} width={13} height={13} />
              </span>
              <span className="min-w-0 flex-1 truncate font-mono">{t.id}</span>
              {t.status === "failed" && <span className="text-destructive">✖</span>}
              <span className="font-mono text-2xs text-muted-foreground tabular-nums">{countsArrow(t.counts)}</span>
            </div>
          );
        })}
        {file && outer && props.path && (
          <button
            type="button"
            onClick={() => openMappingRun(file, { run: outer, path: props.path!, action: props.id })}
            className="flex h-7.5 w-full cursor-pointer items-center gap-1.5 border-0 bg-transparent px-2.5 text-xs text-primary"
          >
            <ExternalIcon width={12} height={12} />
            Open {m.pipeline} with these counts
          </button>
        )}
      </div>
    </Section>
  );
}

/**
 * The callers of a pipeline at its core.from-result (mockup S56b, state open): the mappings that run it, and the
 * fields one of them passes in, after its renames. With several, a list chooses whose fields are shown; first the
 * mapping the pipeline was opened from.
 */
export function CallerParts(props: { path?: string; origin?: MappingOrigin | null }) {
  const callers = useCallers(props.path);
  const [chosen, setChosen] = useState<string | null>(null);
  if (!callers) return null;
  const key = (c: MappingCaller) => `${c.path}#${c.transform}`;
  const origin = props.origin && callers.find((c) => c.path === props.origin!.path && c.transform === props.origin!.action);
  const caller = callers.find((c) => key(c) === chosen) ?? origin ?? callers[0];
  const fields = caller && callerFields(caller);
  const label = (c: MappingCaller) => `${c.name} › ${c.transform}`;
  return (
    <>
      <Section title="Callers" summary={plural(callers.length, "mapping")}>
        {callers.length > 0 ? (
          <div data-testid="callers" className="mx-4 mt-0 mb-3 rounded-md border border-border text-xs">
            {callers.map((c) => (
              <CallerRow key={key(c)} caller={c} />
            ))}
          </div>
        ) : (
          <p className="mx-4 mt-0 mb-3 text-xs text-muted-foreground">No mapping runs this pipeline. Started on its own, it gets no records.</p>
        )}
      </Section>
      {caller && (
        <Section title="Incoming fields" summary={`from ${label(caller)}`}>
          {callers.length > 1 && (
            <select
              aria-label="Fields of the caller"
              value={key(caller)}
              onChange={(e) => setChosen(e.target.value)}
              className={inputClass(false, true) + " mx-4 mb-2 w-[calc(100%-2rem)] cursor-pointer font-mono"}
            >
              {callers.map((c) => (
                <option key={key(c)} value={key(c)}>
                  {label(c)}
                </option>
              ))}
            </select>
          )}
          {fields ? (
            <div data-testid="caller-fields">
              <FieldList schema={fields.schema} notes={fields.notes} />
            </div>
          ) : (
            <NoFields />
          )}
          <p className="mx-4 mt-0 mb-3 text-2xs text-muted-foreground">
            The fields as the caller passes them in, after its renames. With several callers, a list chooses whose fields are shown; started on its own, the
            pipeline gets no records.
          </p>
        </Section>
      )}
    </>
  );
}

/** A mapping or executor that runs the pipeline: its pipeline opens with it selected. */
function CallerRow(props: { caller: MappingCaller }) {
  const catalog = useCatalog("pipeline");
  const c = props.caller;
  const type = c.type ?? mappingType;
  const d = catalog.get(type);
  return (
    <div role="row" className="flex h-7.5 items-center gap-2 border-b border-border px-2.5 last:border-b-0">
      <span className="grid size-5 shrink-0 place-items-center rounded-sm" style={d ? { background: tileColor(d), color: "var(--rn-tiefe-0)" } : undefined}>
        <ActionIcon type={type} known={!!d} width={13} height={13} />
      </span>
      <span className="min-w-0 flex-1 truncate font-mono">
        <button
          type="button"
          title={`Open ${c.path}`}
          onClick={() => openStep(c.path, c.transform)}
          className="cursor-pointer border-0 bg-transparent p-0 font-mono text-xs text-primary underline underline-offset-2"
        >
          {c.name}
        </button>{" "}
        › {c.transform}
      </span>
      <span className="text-2xs text-muted-foreground">{isExecutor(type) ? "executor" : "mapping"}</span>
    </div>
  );
}
