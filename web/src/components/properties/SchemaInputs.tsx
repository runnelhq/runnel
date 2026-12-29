import { useState } from "react";
import type { Schema } from "../../catalog";
import type { Problem } from "../../workflow";
import type { FieldValue } from "./types";
import { Select } from "../ui/Select";
import { Field, TextInput } from "./controls";
import { numberValue } from "./fieldModel";

type InputProps = { label: string; fieldKey: string; required: boolean; schema: Schema; problems: Problem[]; value: unknown; onChange: (value: FieldValue) => void };

/** The transform a data link to this one comes from, e.g. left and right of core.merge-join (S23c). */
export function SourceField(props: InputProps & { sources: string[] }) {
  const { value, sources } = props;
  const current = value === undefined || value === null ? "" : String(value);
  const options = current === "" || sources.includes(current) ? sources : [...sources, current];
  return (
    <Field label={props.label} fieldKey={props.fieldKey} required={props.required} help={props.schema.description} problems={props.problems}>
      {(p) => (
        <Select
          id={p.id}
          labelledBy={p.labelId}
          invalid={p.invalid}
          value={current}
          options={[{ value: "", label: "Not set" }, ...options.map((id) => ({ value: id, label: sources.includes(id) ? id : `${id} (no data link)` }))]}
          onChange={(v) => props.onChange(v || null)}
        />
      )}
    </Field>
  );
}

/** A choice of the values of an enum; empty is the default. */
export function EnumField(props: InputProps) {
  const { schema: s, value } = props;
  const current = value === undefined ? "" : String(value);
  return (
    <Field label={props.label} fieldKey={props.fieldKey} required={props.required} help={s.description} problems={props.problems}>
      {(p) => (
        <Select
          id={p.id}
          labelledBy={p.labelId}
          invalid={p.invalid}
          value={current}
          options={[
            { value: "", label: s.default !== undefined ? `${String(s.default)} (default)` : "Not set" },
            ...s.enum!.map((v) => ({ value: String(v), label: String(v) })),
          ]}
          onChange={(v) => props.onChange(v || null)}
        />
      )}
    </Field>
  );
}

/** A number; ${…} variables and {{ … }} expressions stay as text, anything else that is not a number is refused. */
export function NumberField(props: InputProps & { help?: string; placeholder?: string }) {
  const { schema: s, value } = props;
  const [localError, setLocalError] = useState<string | null>(null);
  return (
    <Field label={props.label} fieldKey={props.fieldKey} required={props.required} help={props.help} problems={props.problems} localError={localError}>
      {(p) => (
        <TextInput
          {...p}
          value={value === undefined || value === null ? "" : String(value)}
          placeholder={props.placeholder}
          mono
          multiline={s.format === "runnel-text"}
          onCommit={(v) => {
            const read = numberValue(v, s.type === "integer");
            if ("error" in read) return setLocalError(read.error);
            setLocalError(null);
            props.onChange(read.value);
          }}
        />
      )}
    </Field>
  );
}
