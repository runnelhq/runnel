import { useEffect, useEffectEvent, useRef, useState, type ReactNode } from "react";
import {
  extract,
  fieldTypes,
  labelOf,
  lineDiff,
  outputTypes,
  proposeName,
  Refused,
  type DiffLine,
  type Extracted,
  type ExtractValue,
  type Reason,
  type Use,
  type ValueChoice,
} from "../extract";
import { Dialog } from "./Dialog";
import { ChevronIcon, CompositeIcon, InfoIcon } from "./Icons";
import { useReturnFocus } from "./returnFocus";

const validName = /^[a-z][a-z0-9-]*$/;
const input = "h-7 w-full min-w-0 rounded-md border border-input bg-background px-2 text-xs text-foreground focus-field";

/**
 * "Save as building block…" (E45, mockup design/mockups/e45-extract.html): the selected actions move into a
 * new composite action and one step of type project.<name> takes their place. The dialog shows what was
 * found and both files; nothing is written until Save. A selection that cannot be moved shows the reasons.
 */
export function ExtractDialog(props: {
  path: string;
  content: string;
  etag: string;
  ids: string[];
  /** The ids of all actions of the workflow, so that the proposed name is free. */
  actionIds: string[];
  /** Folders the new file can go into, e.g. actions. */
  folders: string[];
  onCancel: () => void;
  /** Both files were written; step is the id of the new step. */
  onSaved: (res: Extracted, step: string) => void;
  /** Selects more actions ("Select … too") and opens the dialog again. */
  onSelect: (ids: string[]) => void;
}) {
  useReturnFocus();
  const { ids } = props;
  // Escape cancels wherever the focus is, as in the other dialogs.
  const cancel = useEffectEvent(props.onCancel);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && !e.defaultPrevented && cancel();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  const [name, setName] = useState(() => proposeName(ids, props.actionIds));
  const [label, setLabel] = useState<string | null>(null);
  const [step, setStep] = useState<string | null>(null);
  const [folder, setFolder] = useState(props.folders[0] ?? "actions");
  const [fields, setFields] = useState<Record<string, ValueChoice>>({});
  const [outputs, setOutputs] = useState<Record<string, ValueChoice>>({});
  const [result, setResult] = useState<Extracted | null>(null);
  const [reasons, setReasons] = useState<Reason[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [tab, setTab] = useState<"action" | "workflow">("action");
  const seq = useRef(0);

  const shownLabel = label ?? labelOf(name);
  const shownStep = step ?? name;
  const file = `${folder}/${name}.action.yaml`;
  const invalid = !validName.test(name)
    ? "The name may have lowercase letters, digits and -, starting with a letter."
    : !shownLabel.trim()
      ? "The building block needs a label."
      : null;
  const request = { path: props.path, content: props.content, file, ids, label: shownLabel, step: shownStep, fields, outputs };
  const key = JSON.stringify(request);

  // The first request goes at once, later ones after a pause in typing.
  const delay = useEffectEvent(() => (result ? 250 : 0));
  useEffect(() => {
    if (invalid) return;
    const n = ++seq.current;
    const t = setTimeout(
      () => {
        extract(JSON.parse(key)).then(
          (res) => {
            if (n !== seq.current) return;
            setResult(res);
            setReasons(null);
            setError(null);
          },
          (err: unknown) => {
            if (n !== seq.current) return;
            if (err instanceof Refused) setReasons(err.reasons);
            else setError(err instanceof Error ? err.message : String(err));
          },
        );
      },
      delay(),
    );
    return () => clearTimeout(t);
  }, [key, invalid]);

  // Refused before anything could be shown: the reasons alone (state "rejected").
  if (reasons && !result) {
    const more = [...new Set(reasons.flatMap((r) => r.select ?? []))];
    return (
      <Dialog
        title="Cannot save as building block"
        onCancel={props.onCancel}
        icon={<CompositeIcon width={15} height={15} />}
        iconClass="bg-warning-soft text-warning"
        wide
        actions={[
          { label: "Close", onClick: props.onCancel },
          ...(more.length > 0 ? [{ label: `Select ${joinText(more)} too`, tone: "primary" as const, onClick: () => props.onSelect([...ids, ...more]) }] : []),
        ]}
      >
        <p>
          The {ids.length === 1 ? "selected action" : `${ids.length} selected actions`} {join(ids, (id) => <b className="font-mono">{id}</b>)} cannot be moved
          into one block:
        </p>
        <Reasons reasons={reasons} />
      </Dialog>
    );
  }

  const save = () => {
    setSaving(true);
    extract({ ...request, save: true, etag: props.etag }).then(
      (res) => props.onSaved(res, shownStep),
      (err: unknown) => {
        setSaving(false);
        if (err instanceof Refused) setReasons(err.reasons);
        else setError(err instanceof Error ? err.message : String(err));
      },
    );
  };
  const problems = result?.problems.filter((p) => p.severity === "error") ?? [];
  const blocked = invalid ?? (reasons ? "" : error);
  const canSave = !!result && !saving && blocked === null && problems.length === 0;
  const fileName = (p: string) => p.slice(p.lastIndexOf("/") + 1);

  return (
    <div className="fixed inset-0 z-50 grid place-items-center bg-tiefe-950/45" onMouseDown={(e) => e.target === e.currentTarget && props.onCancel()}>
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Save as building block"
        className="flex max-h-[min(720px,calc(100vh-32px))] w-250 max-w-[calc(100vw-32px)] flex-col rounded-xl border border-border bg-popover text-popover-foreground shadow-lg"
        onKeyDown={(e) => {
          if (e.key === "Enter" && e.target instanceof HTMLInputElement && canSave) save();
        }}
      >
        <div className="border-b border-border px-5 pt-4 pb-2.5">
          <h2 className="m-0 mb-1.5 flex items-center gap-2.5 text-md font-semibold">
            <span className="inline-grid size-7 place-items-center rounded-full bg-muted text-muted-foreground">
              <CompositeIcon width={15} height={15} />
            </span>
            Save as building block
          </h2>
          <p className="m-0 text-xs text-muted-foreground">
            Moves the {ids.length === 1 ? "selected action" : `${ids.length} selected actions`} into a composite action and puts one step of type{" "}
            <span className="font-mono">project.{name}</span> in their place. Nothing is written until you choose Save.
          </p>
        </div>
        <div className="grid min-h-0 flex-1 grid-cols-[470px_1fr]">
          <div className="overflow-auto border-r border-border px-5 py-3.5">
            <div className="grid grid-cols-2 gap-3">
              <Field label="Name" hint={`type project.${name}`} required>
                <input autoFocus aria-label="Name" className={input + " font-mono"} value={name} onChange={(e) => setName(e.target.value)} />
              </Field>
              <Field label="Label" hint="label" required>
                <input aria-label="Label" className={input} value={shownLabel} onChange={(e) => setLabel(e.target.value)} />
              </Field>
              <Field label="New file">
                <select aria-label="New file" className={input + " font-mono"} value={folder} onChange={(e) => setFolder(e.target.value)}>
                  {props.folders.map((f) => (
                    <option key={f} value={f}>
                      {f}/{name}.action.yaml
                    </option>
                  ))}
                </select>
              </Field>
              <Field label="Step in its place" hint="id">
                <input aria-label="Step in its place" className={input + " font-mono"} value={shownStep} onChange={(e) => setStep(e.target.value)} />
              </Field>
            </div>
            {invalid && <p className="mt-2 mb-0 text-xs text-destructive">✖ {invalid}</p>}
            {reasons && <Reasons reasons={reasons} />}
            {error && !reasons && <p className="mt-2 mb-0 text-xs text-destructive">✖ {error}</p>}
            {result && (
              <>
                <Section title="Fields under with:" sum={count(result.fields.length, "value", "from outside")}>
                  <Values values={result.fields} types={fieldTypes} chosen={fields} onChoose={setFields} head="Value from this workflow" />
                </Section>
                <Section title="Outputs" sum={`${result.outputs.length} used later`}>
                  <Values values={result.outputs} types={outputTypes} chosen={outputs} onChoose={setOutputs} head="Value inside" />
                </Section>
                <Section title="Links" sum={`${result.links.length} hung on ${shownStep}`}>
                  <ul className="m-0 list-none p-0 text-2xs">
                    {result.links.map((l, i) => (
                      <li key={i} className="flex items-center gap-1.5 py-0.75">
                        <b className="font-mono">{l.from}</b>
                        <span className="text-muted-foreground">→</span>
                        <b className="font-mono">{l.to}</b>
                        <span className="ml-auto text-muted-foreground">
                          was {l.was.join(", ")}
                          {l.when ? ` · when: ${l.when}` : ""}
                        </span>
                      </li>
                    ))}
                  </ul>
                  {result.references > 0 && (
                    <div className="mt-1.5 flex items-start gap-1.5 text-2xs text-muted-foreground">
                      <InfoIcon width={13} height={13} className="mt-px shrink-0" />
                      <span>
                        {count(result.references, "expression")} in later steps now read <span className="font-mono">results.{shownStep}.output…</span> instead of
                        the results of the moved actions.
                      </span>
                    </div>
                  )}
                </Section>
              </>
            )}
          </div>
          <div className="flex min-h-0 min-w-0 flex-col bg-background">
            <div role="tablist" className="flex h-8 flex-none items-center gap-0.5 border-b border-border px-2">
              <Tab active={tab === "action"} onClick={() => setTab("action")}>
                <CompositeIcon width={13} height={13} />
                {name}.action.yaml
                <span className="rounded-sm bg-success-soft px-1 text-[10px] text-success">new</span>
              </Tab>
              <Tab active={tab === "workflow"} onClick={() => setTab("workflow")}>
                {fileName(props.path)}
                <span className="text-muted-foreground">changes</span>
              </Tab>
            </div>
            <div className="min-h-0 flex-1 overflow-auto py-1.5 font-mono text-2xs leading-relaxed" data-testid="extract-preview">
              {result &&
                (tab === "action"
                  ? result.action.replace(/\r\n/g, "\n").replace(/\n$/, "").split("\n").map((t, i) => <YamlLine key={i} line={{ kind: "same", text: t }} n={i + 1} />)
                  : lineDiff(props.content, result.workflow).map((l, i) => <YamlLine key={i} line={l} />))}
            </div>
          </div>
        </div>
        {problems.length > 0 && (
          <ul className="m-0 border-t border-border px-5 py-2 text-xs text-destructive" data-testid="extract-problems">
            {problems.map((p, i) => (
              <li key={i} className="list-none">
                {p.file}
                {p.line ? `:${p.line}` : ""}: {p.message}
              </li>
            ))}
          </ul>
        )}
        <div className="flex items-center gap-2 border-t border-border px-5 py-3">
          <small className="text-muted-foreground">
            Changes 2 files: creates <span className="font-mono">{file}</span>, changes <span className="font-mono">{fileName(props.path)}</span>
          </small>
          <span className="flex-1" />
          <button type="button" onClick={props.onCancel} className="inline-flex h-7 cursor-pointer items-center rounded-md border border-input bg-background px-2.5 text-xs font-medium hover:bg-muted">
            Cancel
          </button>
          <button
            type="button"
            disabled={!canSave}
            onClick={save}
            className="inline-flex h-7 cursor-pointer items-center rounded-md border border-primary bg-primary px-2.5 text-xs font-medium text-primary-foreground disabled:cursor-default disabled:opacity-50"
          >
            Save
          </button>
        </div>
      </div>
    </div>
  );
}

function Field(props: { label: string; hint?: string; required?: boolean; children: ReactNode }) {
  return (
    <label className="block">
      <span className="mb-1 flex items-center gap-1 text-xs font-medium">
        {props.label}
        {props.required && (
          <span className="text-destructive" title="Required">
            *
          </span>
        )}
        {props.hint && <span className="ml-auto font-mono text-[10px] font-normal text-muted-foreground">{props.hint}</span>}
      </span>
      {props.children}
    </label>
  );
}

function Section(props: { title: string; sum: string; children: ReactNode }) {
  return (
    <section className="mt-3 border-t border-border pt-2.5">
      <h4 className="m-0 mb-2 flex items-center gap-1.5 text-xs font-semibold">
        <ChevronIcon open width={12} height={12} />
        {props.title}
        <span className="ml-auto text-2xs font-normal text-muted-foreground">{props.sum}</span>
      </h4>
      {props.children}
    </section>
  );
}

/** The fields or outputs found, with their names and types to choose. */
function Values(props: {
  values: ExtractValue[];
  types: string[];
  chosen: Record<string, ValueChoice>;
  onChoose: (c: Record<string, ValueChoice>) => void;
  head: string;
}) {
  if (props.values.length === 0) return <p className="m-0 text-2xs text-muted-foreground">None.</p>;
  const choose = (key: string, c: ValueChoice) => props.onChoose({ ...props.chosen, [key]: { ...props.chosen[key], ...c } });
  const cell = "border-t border-border py-1 pr-1.5 align-top";
  return (
    <table className="mb-1 w-full border-collapse text-2xs">
      <thead>
        <tr className="text-left text-[10px] text-muted-foreground">
          <th className="w-24 pr-1.5 pb-1 font-semibold">Name</th>
          <th className="w-20 pr-1.5 pb-1 font-semibold">Type</th>
          <th className="pb-1 font-semibold">{props.head}</th>
        </tr>
      </thead>
      <tbody>
        {props.values.map((v) => (
          <tr key={v.key}>
            <td className={cell}>
              <input
                aria-label={`Name of ${v.key}`}
                className={input + " h-6 px-1.5 font-mono text-2xs"}
                value={props.chosen[v.key]?.name ?? v.name}
                onChange={(e) => choose(v.key, { name: e.target.value })}
              />
            </td>
            <td className={cell}>
              <select
                aria-label={`Type of ${v.key}`}
                className={input + " h-6 px-1 text-2xs"}
                value={props.chosen[v.key]?.type ?? v.type ?? (props.types === fieldTypes ? "string" : "any")}
                onChange={(e) => choose(v.key, { type: e.target.value })}
              >
                {props.types.map((t) => (
                  <option key={t}>{t}</option>
                ))}
              </select>
            </td>
            <td className={cell}>
              <span className="font-mono [overflow-wrap:anywhere] text-expression">{v.value}</span>
              {v.secret && <span className="ml-1 text-muted-foreground">secret</span>}
              <span className="block text-[10px] text-muted-foreground">used by {usedBy(v.usedBy)}</span>
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function Reasons(props: { reasons: Reason[] }) {
  return (
    <ul className="m-0 mt-2 list-none p-0" data-testid="extract-reasons">
      {props.reasons.map((r, i) => (
        <li key={i} className="mb-2 flex gap-2 text-xs text-foreground">
          <span className="inline-grid size-4.5 shrink-0 place-items-center rounded-full bg-warning-soft text-[10px] font-bold text-warning">!</span>
          <span>
            {r.text}.{r.hint && <small className="block text-muted-foreground">{r.hint}</small>}
          </span>
        </li>
      ))}
    </ul>
  );
}

export function Tab(props: { active: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      role="tab"
      aria-selected={props.active}
      onClick={props.onClick}
      className="inline-flex h-6.5 cursor-pointer items-center gap-1.5 rounded-sm border-0 bg-transparent px-2.5 text-xs text-muted-foreground aria-selected:bg-muted aria-selected:font-medium aria-selected:text-foreground"
    >
      {props.children}
    </button>
  );
}

/** A line of YAML with its number, added or removed lines marked (+ and −). */
export function YamlLine(props: { line: DiffLine; n?: number }) {
  const { kind, text } = props.line;
  const bg = kind === "add" ? "bg-success-soft" : kind === "del" ? "bg-danger-soft" : "";
  const mark = kind === "add" ? "+" : kind === "del" ? "−" : kind === "gap" ? "⋮" : (props.n ?? "");
  return (
    <div className={`grid grid-cols-[40px_1fr] whitespace-pre ${bg}`} data-kind={kind}>
      <span className={"pr-3 text-right select-none " + (kind === "add" ? "text-success" : kind === "del" ? "text-destructive" : "text-muted-foreground")}>{mark}</span>
      <span className={kind === "gap" ? "text-muted-foreground" : ""}>{kind === "gap" ? text : highlight(text)}</span>
    </div>
  );
}

/** Colors a line of YAML: comments, keys and expressions. */
function highlight(line: string): ReactNode {
  if (line.trimStart().startsWith("#")) return <span className="text-muted-foreground">{line}</span>;
  const m = /^(\s*(?:-\s+)?)([A-Za-z_][\w-]*)(:)(.*)$/.exec(line);
  const rest = m ? m[4] : line;
  const parts = rest.split(/(\{\{.*?\}\})/g).map((p, i) =>
    p.startsWith("{{") ? (
      <span key={i} className="text-expression">
        {p}
      </span>
    ) : (
      p
    ),
  );
  return m ? (
    <>
      {m[1]}
      <span className="text-primary">{m[2]}</span>
      {m[3]}
      {parts}
    </>
  ) : (
    <>{parts}</>
  );
}

/** "extract · target, list · folder"; "outputs" and "links" of the workflow without a field. */
function usedBy(uses: Use[]): string {
  const by = new Map<string, string[]>();
  for (const u of uses) {
    const fields = by.get(u.step) ?? [];
    if (u.field && !fields.includes(u.field)) fields.push(u.field);
    by.set(u.step, fields);
  }
  return [...by].map(([step, fields]) => (fields.length > 0 ? `${step} · ${fields.join(", ")}` : step)).join(", ");
}

const count = (n: number, noun: string, after = "") => `${n} ${noun}${n === 1 ? "" : "s"}${after ? " " + after : ""}`;

/** "a", "a and b", "a, b and c" as text. */
const joinText = (items: string[]) => (items.length < 2 ? items.join("") : `${items.slice(0, -1).join(", ")} and ${items[items.length - 1]}`);

/** "a", "a and b", "a, b and c". */
function join(items: string[], render?: (s: string) => ReactNode): ReactNode {
  const r = render ?? ((s: string) => s);
  return items.map((s, i) => (
    <span key={s}>
      {i > 0 && (i === items.length - 1 ? " and " : ", ")}
      {r(s)}
    </span>
  ));
}
