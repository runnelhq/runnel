import { useContext, useEffect, useRef, useState, type ReactNode } from "react";
import type { Problem } from "../../workflow";
import { ChevronIcon } from "../Icons";
import { applyDelay, ReadOnly, waitForPause } from "./types";

export { ReadOnly };

export function Section(props: {
  title: string;
  summary?: string;
  defaultOpen?: boolean;
  /** Opens the section whenever it changes (and is not 0), e.g. to show a field with a problem. */
  reveal?: number;
  children: ReactNode;
}) {
  const [open, setOpen] = useState(props.defaultOpen ?? true);
  useEffect(() => {
    if (props.reveal) setOpen(true);
  }, [props.reveal]);
  return (
    <div className="mt-2 border-t border-border">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className="flex h-8.5 w-full cursor-pointer items-center gap-1.5 border-0 bg-transparent px-4 text-xs font-semibold text-foreground"
      >
        <ChevronIcon open={open} width={12} height={12} className="text-muted-foreground" />
        {props.title}
        {props.summary && <span className="ml-auto font-mono text-2xs font-normal text-muted-foreground">{props.summary}</span>}
      </button>
      {open && props.children}
    </div>
  );
}

let nextFieldId = 0;

/** A labelled field with help text and the problems reported for it. */
export function Field(props: {
  label: string;
  fieldKey: string;
  /** The key shown next to the label, if it differs from fieldKey. */
  keyLabel?: string;
  required?: boolean;
  help?: ReactNode;
  problems?: Problem[];
  /** A problem found before sending, e.g. "Enter a number". */
  localError?: string | null;
  /** Messages shown instead of the problems' own, e.g. with "did you mean …?". */
  messages?: string[];
  /** Corrections offered below the problems, e.g. "Replace with result". */
  fixes?: { label: string; apply: () => void }[];
  /** After the label, e.g. "?" for the help of the connection type. */
  labelEnd?: ReactNode;
  children: (p: { id: string; labelId: string; invalid: boolean }) => ReactNode;
}) {
  const [id] = useState(() => `field-${++nextFieldId}`);
  const readOnly = useContext(ReadOnly);
  const errors = [...(props.localError ? [props.localError] : []), ...(props.messages ?? (props.problems ?? []).map((p) => p.message))];
  const invalid = errors.length > 0;
  return (
    <div className="mb-3 px-4" data-field={props.fieldKey}>
      <label id={`${id}-label`} htmlFor={id} className="mb-1 flex items-baseline gap-1 text-xs font-medium">
        {props.label}
        {props.required && (
          <span className="text-destructive" title="Required" aria-hidden="true">
            *
          </span>
        )}
        {props.labelEnd}
        <span aria-hidden="true" className="ml-auto font-mono text-[10px] font-normal text-muted-foreground">
          {props.keyLabel ?? props.fieldKey}
        </span>
      </label>
      {readOnly ? (
        <fieldset disabled className="contents">
          {props.children({ id, labelId: `${id}-label`, invalid })}
        </fieldset>
      ) : (
        props.children({ id, labelId: `${id}-label`, invalid })
      )}
      {invalid ? (
        <div role="alert" className="mt-1 text-2xs text-destructive">
          {errors.map((e, i) => (
            <div key={i}>✖ {e}</div>
          ))}
          {!readOnly && props.fixes?.map((f) => (
            <button
              key={f.label}
              type="button"
              onClick={f.apply}
              className="mt-1 inline-flex h-4.5 cursor-pointer items-center rounded-sm border border-border bg-background px-1.5 text-2xs text-foreground hover:bg-muted"
            >
              {f.label}
            </button>
          ))}
        </div>
      ) : (
        props.help && <div className="mt-1 text-2xs text-muted-foreground">{props.help}</div>
      )}
    </div>
  );
}

export const inputClass = (invalid: boolean, mono?: boolean, variable?: boolean) =>
  "block w-full min-h-7.5 rounded-md border bg-background px-2 " +
  (variable ? "text-expression " : "text-foreground ") +
  (mono ? "font-mono text-xs " : "text-sm ") +
  (invalid ? "border-destructive outline-2 outline-danger-soft" : "focus-field border-input") +
  " disabled:bg-muted disabled:text-muted-foreground";

/**
 * A text field that applies its value after a pause in typing and when it is left.
 * While it has the focus, changes from outside (e.g. after a reload) do not replace
 * what is being typed.
 */
export function TextInput(props: {
  id: string;
  labelId?: string;
  /** The name for screen readers of a field without a label, e.g. in a table. */
  name?: string;
  invalid: boolean;
  value: string;
  placeholder?: string;
  mono?: boolean;
  multiline?: boolean;
  onCommit: (value: string) => void;
}) {
  const { value, onCommit } = props;
  const [text, setText] = useState(value);
  const focused = useRef(false);
  const committed = useRef(value);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const pending = useRef<() => void>(() => undefined);

  useEffect(() => {
    committed.current = value;
    if (!focused.current) setText(value);
  }, [value]);
  // A change still waiting for the pause is applied before saving and when the field goes away.
  useEffect(() => {
    const done = waitForPause(() => pending.current());
    return () => {
      done();
      pending.current();
    };
  }, []);

  const commit = (v: string) => {
    clearTimeout(timer.current ?? undefined);
    pending.current = () => undefined;
    if (v === committed.current) return;
    committed.current = v;
    onCommit(v);
  };
  const change = (v: string) => {
    setText(v);
    clearTimeout(timer.current ?? undefined);
    timer.current = setTimeout(() => commit(v), applyDelay);
    pending.current = () => commit(v);
  };
  const variable = /^\$\{[^}]+\}$/.test(text.trim());
  const common = {
    id: props.id,
    "aria-labelledby": props.labelId,
    "aria-label": props.name,
    value: text,
    placeholder: props.placeholder,
    "aria-invalid": props.invalid,
    onFocus: () => {
      focused.current = true;
    },
    onBlur: () => {
      focused.current = false;
      commit(text);
    },
    className: inputClass(props.invalid, props.mono || variable, variable),
  };
  if (props.multiline) {
    return (
      <textarea
        {...common}
        rows={Math.min(12, Math.max(3, text.split("\n").length))}
        onChange={(e) => change(e.target.value)}
        className={common.className + " resize-y py-1.5"}
      />
    );
  }
  return (
    <input
      {...common}
      onChange={(e) => change(e.target.value)}
      onKeyDown={(e) => {
        if (e.key === "Enter") commit(text);
      }}
    />
  );
}

export function Segmented(props: {
  label: string;
  value: string | undefined;
  options: [string, ReactNode][];
  disabled?: boolean;
  /** Options that cannot be chosen (the chosen one stays selectable). */
  disabledOptions?: string[];
  /** Tooltips of the options. */
  titles?: Record<string, string>;
  /** Options as wide as their text instead of equally wide (e.g. Join, mockup E26). */
  fit?: boolean;
  onChange: (value: string) => void;
}) {
  return (
    <div role="group" aria-label={props.label} className="flex gap-0.5 rounded-md border border-border bg-muted p-0.5">
      {props.options.map(([v, label]) => (
        <button
          key={v}
          type="button"
          aria-pressed={props.value === v}
          title={props.titles?.[v]}
          disabled={props.disabled || props.disabledOptions?.includes(v)}
          onClick={() => props.value !== v && props.onChange(v)}
          className={(props.fit ? "inline-flex flex-auto items-baseline justify-center gap-1 whitespace-nowrap" : "flex-1") + " cursor-pointer rounded-sm border-0 bg-transparent px-1.5 py-0.75 text-xs text-muted-foreground aria-pressed:bg-background aria-pressed:text-foreground aria-pressed:shadow-sm disabled:cursor-default disabled:opacity-50"}
        >
          {label}
        </button>
      ))}
    </div>
  );
}

export function Check(props: {
  checked: boolean;
  label: string;
  help?: string;
  fieldKey?: string;
  problems?: Problem[];
  onChange: (on: boolean) => void;
}) {
  const readOnly = useContext(ReadOnly);
  return (
    <div className="mb-3 px-4" data-field={props.fieldKey}>
      <label className="flex cursor-pointer items-start gap-2 text-xs">
        <input
          type="checkbox"
          disabled={readOnly}
          checked={props.checked}
          onChange={(e) => props.onChange(e.target.checked)}
          className="mt-0.5 size-4 shrink-0 accent-primary"
        />
        <span>
          {props.label}
          {props.help && <small className="block text-2xs text-muted-foreground">{props.help}</small>}
        </span>
      </label>
      {(props.problems ?? []).map((p, i) => (
        <div key={i} role="alert" className="mt-1 text-2xs text-destructive">
          ✖ {p.message}
        </div>
      ))}
    </div>
  );
}

/** Problems at a YAML path below base, e.g. "$.links[2]" and field "when". */
export function problemsAt(problems: Problem[], base: string, field: string) {
  const path = base === "$" ? `$.${field}` : `${base}.${field}`;
  return problems.filter((p) => p.path === path || p.path?.startsWith(path + ".") || p.path?.startsWith(path + "["));
}

/** A whole number with − and + buttons; typed values apply when the field is left or Enter is pressed. */
export function Stepper(props: { id: string; labelId?: string; invalid: boolean; value: number; min: number; max: number; onCommit: (n: number) => void }) {
  const { value, min, max, onCommit } = props;
  const [text, setText] = useState(String(value));
  useEffect(() => setText(String(value)), [value]);
  const commit = (n: number) => {
    const clamped = Math.min(max, Math.max(min, n));
    setText(String(clamped));
    if (clamped !== value) onCommit(clamped);
  };
  const typed = () => {
    const n = Number(text);
    if (text.trim() === "" || !Number.isInteger(n)) setText(String(value));
    else commit(n);
  };
  const button =
    "grid w-7 cursor-pointer place-items-center border border-l-0 border-input bg-background text-muted-foreground hover:bg-muted hover:text-foreground disabled:cursor-default disabled:opacity-50 last:rounded-r-md";
  return (
    <div className="flex">
      <input
        id={props.id}
        aria-labelledby={props.labelId}
        aria-invalid={props.invalid}
        inputMode="numeric"
        value={text}
        onChange={(e) => setText(e.target.value)}
        onBlur={typed}
        onKeyDown={(e) => e.key === "Enter" && typed()}
        className={inputClass(props.invalid, true) + " rounded-r-none"}
      />
      <button type="button" aria-label="Fewer" title="Fewer" disabled={value <= min} onClick={() => commit(value - 1)} className={button}>
        −
      </button>
      <button type="button" aria-label="More" title="More" disabled={value >= max} onClick={() => commit(value + 1)} className={button}>
        +
      </button>
    </div>
  );
}

export function ProblemList(props: { problems: Problem[] }) {
  if (props.problems.length === 0) return null;
  return (
    <ul className="mx-4 mt-0 mb-3 list-none rounded-md bg-danger-soft px-2.5 py-1.5 text-2xs text-destructive">
      {props.problems.map((p, i) => (
        <li key={i}>
          {p.severity === "error" ? "✖" : "⚠"} {p.message}
        </li>
      ))}
    </ul>
  );
}
