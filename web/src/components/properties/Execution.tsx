import { useState } from "react";
import type { Action, Problem } from "../../workflow";
import type { ExprContext } from "../../expressions";
import type { FieldValue } from "./types";
import { Check, Field, Section, Segmented, Stepper, TextInput } from "./controls";
import { asExpression, ExpressionField } from "./ExpressionField";

export function RetryFields(props: { action: Action; problems: Problem[]; onSet: (field: string, value: FieldValue) => void }) {
  const { retry } = props.action;
  const [localError, setLocalError] = useState<string | null>(null);
  const attempts = retry?.attempts ?? 0;
  return (
    <>
      <Field
        label="Retry"
        fieldKey="retry"
        help="Attempts in total · backoff before the second attempt"
        problems={props.problems}
        localError={localError}
      >
        {(p) => (
          <div className="grid grid-cols-2 gap-2">
            <TextInput
              id={p.id}
              invalid={p.invalid}
              mono
              value={retry?.attempts !== undefined ? String(retry.attempts) : ""}
              placeholder="1"
              onCommit={(v) => {
                if (v === "") {
                  setLocalError(null);
                  return props.onSet("attempts", null);
                }
                const n = Number(v);
                if (!Number.isInteger(n) || n < 1) {
                  setLocalError("Attempts: enter a whole number of 1 or more");
                  return;
                }
                setLocalError(null);
                props.onSet("attempts", n);
              }}
            />
            <TextInput
              id={`${p.id}-backoff`}
              invalid={p.invalid}
              mono
              value={retry?.backoff ?? ""}
              placeholder="e.g. 30s"
              onCommit={(v) => props.onSet("backoff", v || null)}
            />
          </div>
        )}
      </Field>
      <Field label="Backoff strategy" fieldKey="retry.strategy">
        {() => (
          <Segmented
            label="Backoff strategy"
            value={retry?.strategy ?? "fixed"}
            disabled={attempts <= 1}
            options={[
              ["fixed", "Fixed"],
              ["exponential", "Exponential"],
            ]}
            onChange={(v) => props.onSet("strategy", v === "fixed" ? null : v)}
          />
        )}
      </Field>
    </>
  );
}

/**
 * Execution of a transform (mockup S25a): copies, the distribution to several outgoing
 * data links and maxErrors (S17e). Inputs and outputs run in one copy only (they would
 * read or write twice).
 */
export function TransformExecution(props: {
  action: Action;
  parallel: boolean;
  outgoing: number;
  at: (field: string) => Problem[];
  set: (field: string) => (value: FieldValue) => void;
}) {
  const { action, parallel, outgoing, at, set } = props;
  const copies = action.copies || 1;
  const distribution = action.distribution || "copy";
  const canDistribute = outgoing > 1 || distribution === "roundRobin";
  return (
    <>
      <Field
        label="Copies"
        fieldKey="copies"
        problems={at("copies")}
        help={
          parallel
            ? "Instances that share the incoming records; the order of the records is then no longer fixed"
            : `${action.type} runs as one instance (it would read or write the same data more than once)`
        }
      >
        {(p) => (
          <Stepper
            {...p}
            value={copies}
            min={1}
            max={parallel || copies > 1 ? maxCopies : 1}
            onCommit={(n) => set("copies")(n === 1 ? null : n)}
          />
        )}
      </Field>
      <Field
        label="Distribution"
        fieldKey="distribution"
        problems={at("distribution")}
        help={
          !canDistribute
            ? "Only with more than one outgoing data link"
            : distribution === "roundRobin"
              ? "Records go to the data links in turn"
              : "Every outgoing data link gets every record"
        }
      >
        {() => (
          <Segmented
            label="Distribution"
            value={distribution}
            options={[
              ["copy", "Copy to all"],
              ["roundRobin", "Distribute"],
            ]}
            disabledOptions={canDistribute ? [] : ["roundRobin"]}
            onChange={(v) => set("distribution")(v === "copy" ? null : v)}
          />
        )}
      </Field>
      <MaxErrorsField
        fieldKey="maxErrors"
        value={action.maxErrors}
        help="More records on the error links fail the pipeline. Empty: no limit"
        problems={at("maxErrors")}
        onSet={set("maxErrors")}
      />
    </>
  );
}

/**
 * maxErrors of a transform or settings.maxErrors of the pipeline (S17d, S17e): a whole number
 * of 0 or more or ${…}; empty removes it (no limit). Other text is written as it is, so that
 * validate reports it at the field (like copies).
 */
export function MaxErrorsField(props: { fieldKey: string; value?: string; help: string; problems: Problem[]; onSet: (value: FieldValue) => void }) {
  return (
    <Field label="Max errors" fieldKey={props.fieldKey} help={props.help} problems={props.problems}>
      {(p) => (
        <TextInput
          {...p}
          mono
          value={props.value ?? ""}
          placeholder="Empty: no limit"
          onCommit={(v) => {
            const t = v.trim();
            props.onSet(t === "" ? null : /^-?\d+$/.test(t) ? Number(t) : t);
          }}
        />
      )}
    </Field>
  );
}

/** Upper limit of copies (model.MaxCopies). */
const maxCopies = 64;

/**
 * Repetition of an action (roadmap S24b, mockup S25a "foreach"): the list, how many entries
 * run at the same time and whether the first failed entry stops the others.
 */
export function ForEachSection(props: {
  action: Action;
  at: (field: string) => Problem[];
  set: (field: string) => (value: FieldValue) => void;
  ctx: ExprContext;
}) {
  const { action, at, set } = props;
  const parallel = action.parallel || 1;
  const problems = [...at("forEach"), ...at("parallel"), ...at("continueOnEntryError"), ...at("stopOnError")];
  return (
    <Section
      title="For each entry"
      summary={action.forEach ? `${parallel} at a time` : "off"}
      defaultOpen={!!action.forEach || problems.length > 0}
    >
      <ExpressionField
        label="List"
        fieldKey="forEach"
        help="Runs the action once per entry; row is the entry in the configuration. Empty: the action runs once"
        problems={at("forEach")}
        value={action.forEach ?? ""}
        placeholder="e.g. {{ results.list.output }}"
        ctx={props.ctx}
        owner={action.id}
        field={{ action: action.id, key: "forEach" }}
        onCommit={(v) => set("forEach")(asExpression(v) || null)}
      />
      <div className="grid grid-cols-2">
        <Field label="At a time" fieldKey="parallel" keyLabel="parallel" problems={at("parallel")}>
          {(p) => (
            <Stepper {...p} value={parallel} min={1} max={maxParallel} onCommit={(n) => set("parallel")(n === 1 ? null : n)} />
          )}
        </Field>
        <div className="pt-[22px]">
          <Check
            fieldKey="continueOnEntryError"
            checked={!action.continueOnEntryError}
            label="Stop at the first error"
            help="Off: continueOnEntryError"
            problems={[...at("continueOnEntryError"), ...at("stopOnError")]}
            onChange={(on) => set("continueOnEntryError")(on ? null : true)}
          />
        </div>
      </div>
    </Section>
  );
}

/** Upper limit of entries at a time (model.MaxParallel). */
const maxParallel = 64;
