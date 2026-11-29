import { useEffect, useMemo, useState } from "react";
import { locate, type ExprContext } from "../../expressions";
import type { TryField } from "../../tryit";
import type { Problem } from "../../workflow";
import { ExpressionDialog } from "../ExpressionDialog";
import { ExpressionInput } from "../ExpressionInput";
import { Field } from "./controls";

/**
 * A field with variables and expressions: problems of expressions are marked at their
 * position, a misspelt name can be replaced with one click (mockup S35, state "error").
 */
export function ExpressionField(props: {
  label: string;
  fieldKey: string;
  keyLabel?: string;
  required?: boolean;
  help?: string;
  problems: Problem[];
  value: string;
  placeholder?: string;
  multiline?: boolean;
  ctx: ExprContext;
  /** Id of the action or the link, shown in the larger editor. */
  owner?: string;
  /** The field for "Try it" (E25b): of an action or a link; without, only own data. */
  field?: TryField;
  testId?: string;
  /** Opens the larger editor when it changes, e.g. from the card of a link (E23d). */
  expandSeq?: number;
  onCommit: (value: string) => void;
}) {
  const { value, ctx, problems } = props;
  // The larger editor (roadmap S35b) with the text of the field when it was opened.
  const [expanded, setExpanded] = useState<string | null>(null);
  useEffect(() => {
    if (props.expandSeq) setExpanded(value);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- only on a new request
  }, [props.expandSeq]);
  const located = useMemo(
    () => problems.map((p) => ({ problem: p, at: locate(value, p.message, ctx) })),
    [problems, value, ctx],
  );
  const marks = useMemo(() => located.flatMap((l) => (l.at ? [l.at] : [])), [located]);
  const messages = located.map((l) => (l.at?.fix ? `${l.problem.message} – did you mean ${l.at.fix}?` : l.problem.message));
  const fixes = located.flatMap(({ at }) =>
    at?.fix
      ? [{ label: `Replace with ${at.fix}`, apply: () => props.onCommit(value.slice(0, at.from) + at.fix + value.slice(at.to)) }]
      : [],
  );
  return (
    <Field
      label={props.label}
      fieldKey={props.fieldKey}
      keyLabel={props.keyLabel}
      required={props.required}
      help={props.help}
      problems={problems}
      messages={messages}
      fixes={fixes}
    >
      {(p) => (
        <>
          <ExpressionInput
            labelId={p.labelId}
            invalid={p.invalid}
            value={value}
            placeholder={props.placeholder}
            multiline={props.multiline}
            problems={marks}
            ctx={ctx}
            testId={props.testId}
            onCommit={props.onCommit}
            onExpand={setExpanded}
          />
          {expanded !== null && (
            <ExpressionDialog
              label={props.label}
              fieldKey={props.fieldKey}
              owner={props.owner}
              field={props.field}
              value={expanded}
              multiline={props.multiline ?? false}
              problems={expanded === value ? marks : []}
              ctx={ctx}
              onCancel={() => setExpanded(null)}
              onApply={(v) => {
                setExpanded(null);
                if (v !== value) props.onCommit(v);
              }}
            />
          )}
        </>
      )}
    </Field>
  );
}

/** Wraps a condition in {{ … }} if it is not an expression yet; "" stays empty. */
export function asExpression(text: string): string {
  const t = text.trim();
  if (t === "") return "";
  if (!t.startsWith("{{")) return `{{ ${t} }}`;
  return t.endsWith("}}") ? t : `${t} }}`;
}
