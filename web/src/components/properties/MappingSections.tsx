import type { Schema } from "../../catalog";
import { blockLabel, blocksOf, useProjectFiles } from "../../files";
import { outgoingOrigins, renamesOf } from "../../mapping";
import { openFile } from "../../reference";
import type { KeyValue, Problem, TransformSchemas } from "../../workflow";
import { ListField, type ListContext } from "../ListField";
import { ExternalIcon } from "../Icons";
import { Field, inputClass, Section } from "./controls";
import { FieldList, NoFields } from "./FieldList";
import { splitProblems } from "./fieldModel";
import type { FieldValue } from "./types";

/**
 * The pipeline of a mapping (mockup S56b): a choice of the pipelines of the project by name
 * (ADR 0032) and "Open"; a name that is not found stays as it is.
 */
export function PipelinePick(props: { value: unknown; schema: Schema; problems: Problem[]; onChange: (v: FieldValue) => void }) {
  const files = useProjectFiles();
  const blocks = blocksOf(files, "pipeline");
  const name = typeof props.value === "string" ? props.value : "";
  const file = blocks.find((b) => b.name === name)?.path;
  return (
    <Field label="Pipeline" fieldKey="with.pipeline" required help={props.schema.description} problems={props.problems}>
      {(f) => (
        <div className="flex gap-1.5">
          <select
            id={f.id}
            value={name}
            aria-invalid={f.invalid}
            onChange={(e) => e.target.value && props.onChange(e.target.value)}
            className={inputClass(f.invalid, true) + " min-w-0 cursor-pointer font-mono"}
          >
            {!name && <option value="">Choose a pipeline</option>}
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
              onClick={() => openFile(file)}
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

/** The sections of a mapping after its configuration (mockup S56b): fields in and out, outgoing fields. */
export function MappingParts(props: {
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
      {side("input")}
      {side("output")}
      <OutgoingFields schemas={props.schemas} output={props.with?.output} pipeline={name} />
    </>
  );
}
