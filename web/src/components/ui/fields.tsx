import type { InputHTMLAttributes, ReactNode, Ref, TextareaHTMLAttributes } from "react";
import { CheckIcon } from "../Icons";

/** 30 px, or 24 px in tables and panels. */
export type FieldSize = "normal" | "small";

/** The frame of a field (mockup E55). code: monospace, only for paths, SQL, expressions and addresses; variable: the value is a ${…}. */
export function fieldClass(o: { size?: FieldSize; invalid?: boolean; code?: boolean; variable?: boolean } = {}): string {
  const small = o.size === "small";
  return (
    "block w-full rounded-md border bg-background px-2 placeholder:text-muted-foreground disabled:bg-muted disabled:text-muted-foreground " +
    (o.variable ? "text-expression " : "text-foreground ") +
    (small ? "min-h-6 " : "min-h-7.5 ") +
    (o.code ? "font-mono text-xs " : small ? "text-xs " : "text-sm ") +
    (o.invalid ? "border-destructive outline-2 outline-danger-soft" : "focus-field border-input not-disabled:hover:border-status-skipped")
  );
}

type FieldProps = { size?: FieldSize; invalid?: boolean; code?: boolean };

export function TextField({ size, invalid, code, className, ...rest }: FieldProps & Omit<InputHTMLAttributes<HTMLInputElement>, "size"> & { ref?: Ref<HTMLInputElement> }) {
  return <input {...rest} aria-invalid={invalid || undefined} className={fieldClass({ size, invalid, code }) + (className ? " " + className : "")} />;
}

export function TextArea({ size, invalid, code, className, ...rest }: FieldProps & TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return <textarea {...rest} aria-invalid={invalid || undefined} className={fieldClass({ size, invalid, code }) + " resize-y py-1.5" + (className ? " " + className : "")} />;
}

/** The box of a checkbox, a setting of the file; its label belongs around or beside it. */
export function Checkbox({ invalid, ...rest }: { invalid?: boolean } & Omit<InputHTMLAttributes<HTMLInputElement>, "type" | "className">) {
  return (
    <span className="relative inline-grid size-4 shrink-0 place-items-center">
      <input
        type="checkbox"
        {...rest}
        aria-invalid={invalid || undefined}
        className={
          "peer m-0 size-4 focus-visible:outline-offset-2 cursor-pointer appearance-none rounded-sm border bg-background checked:border-primary checked:bg-primary disabled:cursor-default disabled:opacity-50 " +
          (invalid ? "border-destructive" : "border-input not-disabled:not-checked:hover:border-status-skipped")
        }
      />
      <CheckIcon width={12} height={12} className="pointer-events-none absolute hidden text-primary-foreground peer-checked:block" />
    </span>
  );
}

/** Turns a whole thing on or off, at once. */
export function Switch(props: { label: string; checked: boolean; disabled?: boolean; onChange: (on: boolean) => void }) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={props.checked}
      aria-label={props.label}
      disabled={props.disabled}
      onClick={() => props.onChange(!props.checked)}
      className="relative h-4.5 w-7.5 shrink-0 cursor-pointer rounded-full border-0 bg-status-skipped p-0 after:absolute after:top-0.5 after:left-0.5 after:size-3.5 after:rounded-full after:bg-background after:transition-[left] aria-checked:bg-primary aria-checked:after:left-3.5 focus-visible:outline-offset-2 disabled:cursor-default disabled:opacity-50 motion-reduce:after:transition-none"
    />
  );
}

/** The line above a field: its label and, at the end, its key in the file. */
export function FieldLabel(props: { id?: string; htmlFor?: string; required?: boolean; fieldKey?: ReactNode; end?: ReactNode; children: ReactNode }) {
  return (
    <label id={props.id} htmlFor={props.htmlFor} className="mb-1 flex items-baseline gap-1 text-xs font-medium text-foreground">
      {props.children}
      {props.required && (
        <span className="text-status-failed" title="Required" aria-hidden="true">
          *
        </span>
      )}
      {props.end}
      {props.fieldKey && (
        <span aria-hidden="true" className="ml-auto font-mono text-2xs font-normal text-muted-foreground">
          {props.fieldKey}
        </span>
      )}
    </label>
  );
}
