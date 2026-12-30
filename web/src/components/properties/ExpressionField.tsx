import { useContext, useEffect, useEffectEvent, useMemo, useState, type ReactNode } from "react";
import { locate, type ExprContext } from "../../expressions";
import { TryContext, type TryField } from "../../tryit";
import type { Problem } from "../../workflow";
import { ExpressionDialog, ExpressionInput } from "../lazy";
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
  /** Passed as written, e.g. SQL: no variables and expressions, also not in the larger editor. */
  literal?: boolean;
  ctx: ExprContext;
  /** Id of the action or the link, shown in the larger editor. */
  owner?: string;
  /** The field for "Try it" (E25b): of an action or a link; without, only own data. */
  field?: TryField;
  testId?: string;
  /** Opens the larger editor when it changes, e.g. from the card of a link (E23d). */
  expandSeq?: number;
  /** After the label, and below the input (e.g. the connection per environment, E57b). */
  labelEnd?: ReactNode;
  below?: ReactNode;
  autoFocus?: boolean;
  onCommit: (value: string) => void;
}) {
  const { value, ctx, problems, literal } = props;
  const trySource = useContext(TryContext);
  // The larger editor (roadmap S35b) with the text of the field when it was opened.
  const [expanded, setExpanded] = useState<string | null>(null);
  // Only a new request opens it, with the text of that moment.
  const expand = useEffectEvent(() => setExpanded(value));
  useEffect(() => {
    if (props.expandSeq) expand();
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
      labelEnd={props.labelEnd}
    >
      {(p) => (
        <>
          <ExpressionInput
            labelId={p.labelId}
            invalid={p.invalid}
            value={value}
            placeholder={props.placeholder}
            multiline={props.multiline}
            literal={literal}
            problems={marks}
            ctx={ctx}
            testId={props.testId}
            autoFocus={props.autoFocus}
            onCommit={props.onCommit}
            onExpand={setExpanded}
          />
          {props.below}
          {expanded !== null && (
            <TryContext.Provider value={literal ? null : trySource}>
              <ExpressionDialog
                label={props.label}
                fieldKey={props.fieldKey}
                owner={props.owner}
                field={props.field}
                value={expanded}
                multiline={props.multiline ?? false}
                literal={literal}
                problems={expanded === value ? marks : []}
                ctx={ctx}
                onCancel={() => setExpanded(null)}
                onApply={(v) => {
                  setExpanded(null);
                  if (v !== value) props.onCommit(v);
                }}
              />
            </TryContext.Provider>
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
