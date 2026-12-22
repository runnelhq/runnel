import { useState, type ReactNode } from "react";
import { useCatalog } from "../../catalog";
import type { ExprContext } from "../../expressions";
import { executorOutput, namedOutputs, type ExecutorOutput } from "../../mapping";

/** What each output of an executor passes on (mockup S56b, state exlink). */
const outputText: Record<ExecutorOutput, string> = {
  main: "the records unchanged",
  rows: "the records from core.to-result",
  outputs: "the outputs of each run that succeeded",
  results: "one record per run",
};
import { linkKind, type TransformSchemas } from "../../workflow";
import { TrashIcon } from "../Icons";
import { linkColors, linkSymbols, type SettableKind } from "../LinkKinds";
import { Check, Field, ProblemList, problemsAt, Section, Segmented } from "./controls";
import { asExpression, ExpressionField } from "./ExpressionField";
import { FieldList, NoFields } from "./FieldList";
import { LinkRun } from "./RunResults";
import type { PropertiesProps } from "./types";

/**
 * Properties of a link: condition, loop, disabled (mockup E7, state "link"); a condition
 * can be an expression (mockup S35, state "condition").
 */
export function LinkProperties(props: PropertiesProps & { index: number; ctx: ExprContext }) {
  const { index, workflow, problems } = props;
  const l = workflow.links![index];
  // "Expression" chosen, but nothing written yet: the field is shown, the file unchanged.
  const [editing, setEditing] = useState(false);
  const saved = linkKind(l.when);
  const kind = editing ? "expression" : saved;
  const base = `$.links[${index}]`;
  const own = problems.filter((p) => p.path === base || p.path?.startsWith(base + "."));
  const rest = own.filter((p) => !["when", "loop", "disabled"].some((f) => p.path?.startsWith(`${base}.${f}`)));
  const help: Record<string, string> = {
    success: `Followed when ${l.from} has succeeded`,
    failure: `Followed when ${l.from} has failed (after all retries)`,
    always: `Followed when ${l.from} has finished, whatever the result`,
    expression: "Followed when the expression is true",
  };
  return (
    <div data-testid="link-properties">
      <div className="flex items-center gap-2.5 px-4 pt-3.5 pb-1.5">
        <span
          className="grid h-6 min-w-6 place-items-center rounded-full border-[1.5px] border-current bg-card px-1 text-xs font-bold"
          style={{ color: linkColors[kind] }}
        >
          {linkSymbols[kind]}
        </span>
        <div>
          <h3 className="m-0 text-base leading-tight font-semibold">Link</h3>
          <div className="font-mono text-2xs text-muted-foreground">links[{index}]</div>
        </div>
      </div>
      <p className="mx-4 mt-0 mb-2 font-mono text-xs" data-testid="link-ends">
        {l.from} → {l.to}
      </p>
      <LinkRun {...props} index={index} />
      {rest.length > 0 && <ProblemList problems={rest} />}
      <Field label="Condition" fieldKey={kind === "expression" ? "when-kind" : "when"} keyLabel="when" help={kind === "expression" ? undefined : help[kind]}>
        {() => (
          <Segmented
            label="Condition"
            fit
            value={kind}
            options={[
              ["success", "✔ Success"],
              ["failure", "✖ Failure"],
              ["always", "∞ Always"],
              ["expression", "ƒ Expr."],
            ]}
            onChange={(v) => {
              if (v === "expression") return setEditing(true);
              setEditing(false);
              props.onLinkChange(index, { when: v as SettableKind });
            }}
          />
        )}
      </Field>
      {kind === "expression" && (
        <ExpressionField
          label="Expression"
          fieldKey="when"
          help={`${help.expression}. \${…} is replaced before the expression runs`}
          problems={problemsAt(problems, base, "when")}
          value={saved === "expression" ? (l.when ?? "") : "{{  }}"}
          ctx={props.ctx}
          owner={`${l.from} → ${l.to}`}
          field={{ link: index, key: "when" }}
          testId="link-expression"
          expandSeq={props.focus?.key === "when" && props.focus.expand ? props.focus.seq : undefined}
          onCommit={(v) => {
            const when = asExpression(v);
            if (when === "" || when.replace(/\s/g, "") === "{{}}") return;
            setEditing(false);
            props.onLinkChange(index, { when });
          }}
        />
      )}
      <Check
        fieldKey="loop"
        checked={l.loop ?? false}
        label="Loop link"
        help="Leads back to an earlier action; set automatically when a drawn link closes a cycle"
        problems={problemsAt(problems, base, "loop")}
        onChange={(on) => props.onLinkChange(index, { loop: on })}
      />
      <Check
        fieldKey="disabled"
        checked={l.disabled ?? false}
        label="Disabled"
        help="Kept in the file, but never followed (shown dashed)"
        problems={problemsAt(problems, base, "disabled")}
        onChange={(on) => props.onLinkChange(index, { disabled: on })}
      />
      <div className="px-4">
        <button
          type="button"
          onClick={() => props.onDeleteLink(index)}
          className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border border-destructive bg-background px-2.5 text-xs font-medium text-destructive hover:bg-danger-soft"
        >
          <TrashIcon width={14} height={14} />
          Delete link
        </button>
      </div>
    </div>
  );
}

/** Properties of a pipeline link: its type, data or error (mockup S25a, state "link"). */
export function PipelineLinkProperties(props: PropertiesProps & { index: number }) {
  const { index, workflow, problems } = props;
  const l = workflow.links![index];
  const kind = l.type === "error" || l.type === "info" ? l.type : "data";
  const catalog = useCatalog("pipeline");
  const from = workflow.actions?.find((a) => a.id === l.from);
  const d = from ? catalog.get(from.type) : undefined;
  const to = workflow.actions?.find((a) => a.id === l.to);
  // A link of an executor carries its output: main, results, rows or outputs (mockup S56b, state exlink).
  const output = executorOutput(from, l.to);
  // Info is offered for transforms that take lookup data (mockup S23b).
  const infoTarget = !!(to && catalog.get(to.type)?.infoInput);
  const base = `$.links[${index}]`;
  const own = problems.filter((p) => p.path === base || p.path?.startsWith(base + "."));
  const rest = own.filter((p) => !p.path?.startsWith(`${base}.type`));
  const help =
    kind === "info" || infoTarget
      ? "Info is offered for transforms that take lookup data (core.stream-lookup); one info link each"
      : kind === "data"
      ? output
        ? `Passes ${outputText[output]} of ${l.from} on`
        : `Passes the records of ${l.from} on`
      : d && !d.recordErrors
        ? `${d.type} passes no records to error links`
        : `${d?.type ?? l.from} passes records it cannot process to its error links`;
  return (
    <div data-testid="link-properties">
      <div className="flex items-center gap-2.5 px-4 pt-3.5 pb-1.5">
        <span
          className="grid h-6 min-w-6 place-items-center rounded-full border-[1.5px] border-current bg-card px-1 text-xs font-bold"
          style={{ color: linkColors[kind] }}
        >
          {kind === "data" ? "→" : linkSymbols[kind]}
        </span>
        <div>
          <h3 className="m-0 text-base leading-tight font-semibold">Link</h3>
          <div className="font-mono text-2xs text-muted-foreground" data-testid="link-ends">
            {l.from} → {l.to}
          </div>
        </div>
      </div>
      <p className="mx-4 mt-0 mb-2 text-xs text-muted-foreground">
        {kind === "info" ? (
          <>
            Lookup data: <b className="text-foreground">{l.to}</b> reads all records of <b className="text-foreground">{l.from}</b> before it looks up
            the first record of its data links.
          </>
        ) : kind === "data" ? (
          <>
            Records of <b className="text-foreground">{l.from}</b> flow to <b className="text-foreground">{l.to}</b>.
          </>
        ) : (
          <>
            Records that <b className="text-foreground">{l.from}</b> could not process, with the reason.
          </>
        )}
      </p>
      {rest.length > 0 && <ProblemList problems={rest} />}
      <Field label="Type" fieldKey="type" help={help} problems={problemsAt(problems, base, "type")}>
        {() => (
          <Segmented
            label="Type"
            value={kind}
            options={[
              [
                "data",
                <>
                  <span style={{ color: linkColors.data }}>→</span> Data
                </>,
              ],
              ...(infoTarget || kind === "info"
                ? [
                    [
                      "info",
                      <>
                        <span style={{ color: linkColors.info }}>i</span> Info
                      </>,
                    ] as [string, ReactNode],
                  ]
                : []),
              [
                "error",
                <>
                  <span style={{ color: linkColors.error }}>✖</span> Error
                </>,
              ],
            ]}
            onChange={(v) => props.onLinkChange(index, { type: v as "data" | "error" | "info" })}
          />
        )}
      </Field>
      {output && kind === "data" && (
        <Field
          label="Output"
          fieldKey="output"
          keyLabel={output === "main" ? l.from : `${l.from} · with.${output}`}
          help={
            output === "main"
              ? `Gets the records of ${l.from} unchanged once their run has succeeded`
              : `Sets ${output}: ${l.to} on ${l.from}; another link that had this output becomes main`
          }
        >
          {() => (
            <Segmented
              label="Output"
              value={output}
              options={[["main", "main"], ...namedOutputs(from?.type).map((o): [string, string] => [o, o])]}
              onChange={(v) => props.onLinkOutput?.(index, v as ExecutorOutput)}
            />
          )}
        </Field>
      )}
      <LinkFields kind={kind} schemas={props.schemas?.[l.from]} to={l.to} output={output} />
      <div className="px-4">
        <button
          type="button"
          onClick={() => props.onDeleteLink(index)}
          className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border border-destructive bg-background px-2.5 text-xs font-medium text-destructive hover:bg-danger-soft"
        >
          <TrashIcon width={14} height={14} />
          Delete link
        </button>
      </div>
    </div>
  );
}

/** What the records of an output of an executor are, under the fields of its link. */
const fieldNotes: Partial<Record<ExecutorOutput, string>> = {
  results: "One record per run, with the values of its parameters.",
  outputs: "One record per run that succeeded, with the outputs of the workflow.",
};

/** Fields of the records on a pipeline link (mockup S25a, state "link"); those to the target of rows of an executor differ (S25c1). */
function LinkFields(props: { kind: "data" | "error" | "info"; schemas?: TransformSchemas; to: string; output: ExecutorOutput | null }) {
  const s = props.schemas;
  const schema = s ? (props.kind === "error" ? s.errors : (s.targets?.[props.to] ?? s.output)) : undefined;
  return (
    <Section title="Fields on this link" summary={props.output && props.kind === "data" ? props.output : schema ? (schema.open ? "open" : "closed") : undefined}>
      {schema ? <FieldList schema={schema} meta={props.kind === "error"} /> : <NoFields />}
      {props.kind === "data" && props.output && props.output in fieldNotes && (
        <p className="mx-4 mt-0 mb-3 text-2xs text-muted-foreground">{fieldNotes[props.output]}</p>
      )}
      {props.kind === "error" && (
        <p className="mx-4 mt-0 mb-3 text-2xs text-muted-foreground">
          The record goes on unchanged, with the message in <code className="font-mono">_error</code>, the field in{" "}
          <code className="font-mono">_errorField</code> and the id of the transform in <code className="font-mono">_errorTransform</code>.
        </p>
      )}
    </Section>
  );
}
