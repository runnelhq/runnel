import { tileColor, useCatalog, type Schema } from "../../catalog";
import { folderHint, blocksOf, useProjectFiles } from "../../files";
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
import { Field, Section, Segmented } from "./controls";
import { FieldList, NoFields } from "./FieldList";
import { splitProblems } from "./fieldModel";
import type { FieldValue } from "./types";
import { Button, TextButton } from "../ui/Button";
import { Select } from "../ui/Select";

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
          <Select
            id={f.id}
            labelledBy={f.labelId}
            invalid={f.invalid}
            value={name}
            placeholder={`Choose a ${kind}`}
            options={[...(name && !file ? [{ value: name, label: `${name} (not found)` }] : []), ...blocks.map((b) => ({ value: b.name, label: b.name, hint: folderHint(b.folder) }))]}
            onChange={(v) => props.onChange(v)}
            className="min-w-0"
          />
          {file && (
            <Button
              icon={<ExternalIcon width={12} height={12} />}
              tooltip={`Open ${name} (double-click on the transform)`}
              onClick={() => openMapped(file, kind === "pipeline" ? props.from : null)}
            >
              Open
            </Button>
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
              {t.status === "failed" && <span className="text-status-failed">✖</span>}
              <span className="font-mono text-2xs text-muted-foreground tabular-nums">{countsArrow(t.counts)}</span>
            </div>
          );
        })}
        {file && outer && props.path && (
          <Button kind="link" icon={<ExternalIcon width={12} height={12} />} className="mx-2" onClick={() => openMappingRun(file, { run: outer, path: props.path!, action: props.id })}>
            Open {m.pipeline} with these counts
          </Button>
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
            <div className="mx-4 mb-2">
              <Select label="Fields of the caller" value={key(caller)} options={callers.map((c) => ({ value: key(c), label: label(c) }))} onChange={setChosen} />
            </div>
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
        <TextButton mono tooltip={`Open ${c.path}`} onClick={() => openStep(c.path, c.transform)}>
          {c.name}
        </TextButton>{" "}
        › {c.transform}
      </span>
      <span className="text-2xs text-muted-foreground">{isExecutor(type) ? "executor" : "mapping"}</span>
    </div>
  );
}
