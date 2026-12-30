import { useEffect, useState } from "react";
import type { Note, NoteFields, Problem } from "../../workflow";
import { Head } from "../FormHead";
import { InfoIcon, NoteIcon, WarningIcon } from "../Icons";
import { setTypedNote } from "../noteText";
import { Field, problemsAt, Segmented, TextInput } from "./controls";

const looks: [string, string, typeof NoteIcon][] = [
  ["plain", "Plain", NoteIcon],
  ["info", "Info", InfoIcon],
  ["warning", "Warning", WarningIcon],
];

/** Width or height in pixels; empty: the default. */
function SizeField(props: { label: string; field: "width" | "height"; value?: number; placeholder: string; problems: Problem[]; onSet: (fields: NoteFields) => void }) {
  const [error, setError] = useState<string | null>(null);
  return (
    <Field label={props.label} fieldKey={props.field} problems={props.problems} localError={error}>
      {(p) => (
        <TextInput
          {...p}
          value={props.value ? String(props.value) : ""}
          placeholder={props.placeholder}
          onCommit={(text) => {
            const n = Number(text);
            if (text.trim() !== "" && !(n >= 40 && n <= 4000)) return setError("Enter a number from 40 to 4000");
            setError(null);
            props.onSet({ [props.field]: text.trim() === "" ? null : n });
          }}
        />
      )}
    </Field>
  );
}

/** The properties of a note (mockup E41, state edit); the note on the canvas is the preview. */
export function NoteProperties(props: { note: Note; index: number; problems: Problem[]; onSet: (fields: NoteFields) => void }) {
  const { note, index, onSet } = props;
  const at = (field: string) => problemsAt(props.problems, `$.notes[${index}]`, field);
  useEffect(() => () => setTypedNote(null), []);
  return (
    <div data-testid="note-properties">
      <Head panel icon={<NoteIcon width={16} height={16} />} tile={{ background: "var(--muted)", color: "var(--muted-foreground)" }} name="Note" kind="Explains; no effect on a run" />
      <Field
        label="Text"
        fieldKey="text"
        problems={at("text")}
        help={
          <>
            Markdown: **bold**, lists, `code`, [link](docs/orders.md). The note on the canvas is the preview.
          </>
        }
      >
        {(p) => <TextInput {...p} mono multiline rows={9} value={note.text} onText={(text) => setTypedNote({ index, text })} onCommit={(text) => onSet({ text })} />}
      </Field>
      <Field label="Look" fieldKey="style" problems={at("style")}>
        {() => (
          <Segmented
            label="Look"
            value={note.style || "plain"}
            options={looks.map(([value, label, Icon]) => [
              value,
              <>
                <Icon width={14} height={14} />
                {label}
              </>,
            ])}
            onChange={(v) => onSet({ style: v === "plain" ? null : v })}
          />
        )}
      </Field>
      <div className="grid grid-cols-2 [&>*:first-child]:pr-1 [&>*:last-child]:pl-1">
        <SizeField label="Width" field="width" value={note.width} placeholder="240" problems={at("width")} onSet={onSet} />
        <SizeField label="Height" field="height" value={note.height} placeholder="as the text" problems={at("height")} onSet={onSet} />
      </div>
    </div>
  );
}
