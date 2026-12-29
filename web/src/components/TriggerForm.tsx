import { useCallback, useEffect, useMemo, useState } from "react";
import { categoryColor, type Schema } from "../catalog";
import { useReference, type ExprContext } from "../expressions";
import { blockLabelOf, blocksOf } from "../files";
import { useForm, useFormChange, useTriggers, type FieldChange, type RunEdit, type TriggerData, type TriggersInfo } from "../forms";
import { useSchema, useVariables } from "../reference";
import { graphOf, validate, type Action, type Parameter, type Problem } from "../workflow";
import { CopyIcon, PauseIcon, TriggerIcon, TriggerTypeIcon } from "./Icons";
import { explainTriggersOff } from "./StatusBar";
import { FormSection } from "./FormSection";
import { Field, TextInput, inputClass } from "./properties/controls";
import { RetryFields } from "./properties/Execution";
import { SchemaField } from "./properties/SchemaField";
import { SecretInput } from "./SecretField";
import { AfterFields, afterSource } from "./TriggerAfter";
import { SignatureFields, SignatureHelp, signaturePaths } from "./TriggerSignature";

/**
 * A trigger file as a form (mockup E20, design/mockups/e20-forms.html): the type as
 * cards, the fields of the type from the schema (x-runnel-variants) in sections, the
 * schedule in words with the next times, the workflow or pipeline it starts (by name,
 * ADR 0032) and the environment as a choice, the parameters of the target as a table; the state on the server (next and last run) in
 * the head. Each change goes through POST /forms/edit, which changes only its line.
 */

/** The types as cards: label and what they do (mockup E20). */
export const triggerKinds: [type: string, label: string, text: string][] = [
  ["cron", "Schedule", "At set times"],
  ["interval", "Interval", "Every few minutes"],
  ["file", "Folder", "New files in a folder"],
  ["http", "HTTP call", "A call to an address"],
  ["after", "After a run", "When another run ends"],
  ["mail", "Mailbox", "New mails in a mailbox"],
];

const noParams: ExprContext["params"] = [];

/** A workflow or pipeline a trigger can start: value "workflow:<name>" or "pipeline:<name>", with its folder. */
export interface TargetChoice {
  value: string;
  kind: "workflow" | "pipeline";
  name: string;
  folder: string;
}

/** The workflows and pipelines of the project as choices of what a trigger starts. */
export function targetChoices(files: Iterable<string>): TargetChoice[] {
  const list = [...files];
  return (["workflow", "pipeline"] as const).flatMap((kind) => blocksOf(list, kind).map((b) => ({ value: `${kind}:${b.name}`, kind, name: b.name, folder: b.folder })));
}

/** The kind and name of a choice value ("workflow:import" → ["workflow", "import"]). */
export function splitTarget(value: string): ["workflow" | "pipeline", string] {
  const i = value.indexOf(":");
  return [value.slice(0, i) === "pipeline" ? "pipeline" : "workflow", value.slice(i + 1)];
}

/** The text of a choice: the name, and the folder as additional text. */
export const targetLabel = (c: { name: string; folder: string }) => (c.folder ? `${c.name} · ${c.folder}/` : c.name);

/** The choices grouped by kind, Workflows first. */
export function TargetOptions(props: { choices: TargetChoice[] }) {
  return (
    <>
      {(["workflow", "pipeline"] as const).map((kind) => {
        const list = props.choices.filter((c) => c.kind === kind);
        return (
          list.length > 0 && (
            <optgroup key={kind} label={kind === "workflow" ? "Workflows" : "Pipelines"}>
              {list.map((c) => (
                <option key={c.value} value={c.value}>
                  {targetLabel(c)}
                </option>
              ))}
            </optgroup>
          )
        );
      })}
    </>
  );
}


export function TriggerForm(props: {
  path: string;
  text: string;
  /** Whether the text is saved: the server knows only the saved trigger. */
  saved: boolean;
  problems: Problem[];
  /** Files of the project, for the choice of the workflow or pipeline. */
  files: Set<string>;
  onText: (text: string) => void;
  runEdit: RunEdit;
  onError: (message: string) => void;
  onOpenFile?: (path: string) => void;
  /** Shows a run in the list of runs: the run whose end started an after trigger (S74d). */
  onShowRun?: (id: string) => void;
}) {
  const { path, text, onError } = props;
  // The triggers of the server: the state of this one, the chains of after triggers (S74d).
  const triggers = useTriggers(props.saved);
  const form = useForm(path, text);
  const data = form === undefined ? undefined : (form?.trigger ?? null);
  // The fields a new type removed, with the text before it for Undo.
  const [removed, setRemoved] = useState<{ type: string; fields: string[]; before: string } | null>(null);
  const schema = useSchema("trigger");
  const ref = useReference();
  const ctx = useMemo<ExprContext>(() => ({ ref, params: noParams, actions: [] }), [ref]);

  const apply = useFormChange(path, props.runEdit, onError);
  const change = (c: FieldChange) => {
    const before = text;
    const done = apply(c);
    void done.then((r) => r && setRemoved(c.field === "type" && r.removed?.length ? { type: String(c.value), fields: r.removed, before } : null));
    return done;
  };

  if (data === undefined || !schema) return <div className="flex-1" aria-busy="true" />;
  if (data === null) {
    return (
      <div className="grid flex-1 place-items-center p-8 text-center text-xs text-muted-foreground" role="alert">
        The trigger cannot be read as a form; change it in the YAML view.
      </div>
    );
  }
  const variant = schema.properties?.with?.["x-runnel-variants"]?.[data.type];
  const kind = triggerKinds.find(([t]) => t === data.type);
  const enabled = data.enabled !== false;
  const at = (p: string) => props.problems.filter((x) => x.path === p || x.path?.startsWith(p + "."));

  // Sections in the order of their first field; "When" first, "More" folded and last.
  // auth has its own field.
  const sections = new Map<string, [string, Schema][]>([["When", []]]);
  for (const [name, s] of Object.entries(variant?.properties ?? {})) {
    const group = name === "auth" ? "Sign-in" : (s["x-runnel-group"] ?? "More");
    sections.set(group, [...(sections.get(group) ?? []), [name, s]]);
  }
  const order = [...sections.keys()].filter((g) => g !== "More");
  if (sections.has("More")) order.push("More");

  const problemsOf = (group: string) => sections.get(group)!.flatMap(([n]) => at(`$.with.${n}`)).length;

  const fieldOf = ([name, s]: [string, Schema]) => {
    if (name === "auth") return <AuthField key={name} name={data.name} value={data.with.auth} problems={at("$.with.auth")} text={text} onChange={change} onText={props.onText} />;
    if (name === "retry") {
      return (
        <RetryFields
          key={name}
          retry={(data.with.retry ?? undefined) as Action["retry"]}
          problems={at("$.with.retry")}
          fieldKey="with.retry"
          help="Runs for a mail in all · backoff before the second run"
          defaults={{ attempts: 3, backoff: "5m" }}
          onSet={(f, value) => void change({ field: `with.retry.${f}`, value })}
        />
      );
    }
    // moveTo belongs to after: move (ADR 0037).
    const move = name === "moveTo" && data.with.after !== "read";
    if (name === "moveTo" && !move && data.with.moveTo === undefined) return null;
    return (
      <SchemaField
        key={name}
        name={name}
        schema={s}
        required={move || (variant?.required?.includes(name) ?? false)}
        value={data.with[name]}
        problems={props.problems.filter((p) => p.path === `$.with.${name}`)}
        ctx={ctx}
        owner={data.name}
        onChange={(value) => change({ field: `with.${name}`, value })}
        onChangeMap={(map) => change({ field: `with.${name}`, map })}
      />
    );
  };

  return (
    <div className="flex-1 overflow-auto bg-background" data-testid="trigger-form">
      <div className="mx-auto max-w-170 px-7 pt-4 pb-10">
        <div className="mb-1 flex items-center gap-3">
          <span className="grid size-9 shrink-0 place-items-center rounded-md text-tiefe-0" style={{ background: categoryColor.execution }}>
            <TriggerIcon width={20} height={20} />
          </span>
          <div className="min-w-0">
            <h2 className="m-0 text-lg font-semibold">{data.name}</h2>
            <div className="text-xs text-muted-foreground">
              {kind?.[1] ?? data.type} · starts{" "}
              {data.workflow || data.pipeline ? (
                <>
                  {data.workflow ? "workflow" : "pipeline"} <span className="font-mono">{data.workflow || data.pipeline}</span>
                </>
              ) : (
                "nothing yet"
              )}
            </div>
          </div>
          <label className="ml-auto inline-flex cursor-pointer items-center gap-2 text-xs font-medium">
            <button
              type="button"
              role="switch"
              aria-checked={enabled}
              aria-label="Enabled"
              onClick={() => change({ field: "enabled", value: enabled ? false : null })}
              className={"relative h-4.25 w-7.5 shrink-0 cursor-pointer rounded-full border-0 p-0 " + (enabled ? "bg-primary" : "bg-input")}
            >
              <span className={"absolute top-0.5 size-3.25 rounded-full bg-background shadow-sm transition-[left] " + (enabled ? "left-3.75" : "left-0.5")} />
            </button>
            Enabled
            <span className="font-mono text-[10px] font-normal text-muted-foreground">enabled</span>
          </label>
        </div>
        <label className="mb-1 ml-12 flex items-center gap-2 text-xs text-muted-foreground">
          <input
            aria-label="Description"
            defaultValue={data.description ?? ""}
            key={data.description ?? ""}
            placeholder="What the trigger starts and why"
            onBlur={(e) => {
              const v = e.target.value.trim();
              if (v !== (data.description ?? "")) change({ field: "description", value: v === "" ? null : v });
            }}
            className="min-w-0 flex-1 border-0 border-b border-transparent bg-transparent py-0.5 text-xs text-muted-foreground outline-none hover:border-border focus:border-ring"
          />
          <span className="font-mono text-[10px]">description</span>
        </label>
        <ServerState path={path} type={data.type} saved={props.saved} enabled={enabled} list={triggers} source={data.type === "after" ? afterSource(data.with) : undefined} onShowRun={props.onShowRun} />

        <FormSection title="When" summary={data.type} reveal={at("$.type").length + problemsOf("When")}>
          <div role="radiogroup" aria-label="Type" className="mx-4 mb-3 grid grid-cols-3 gap-2">
            {triggerKinds.map(([t, label, what]) => (
              <TypeCard key={t} type={t} label={label} text={what} checked={t === data.type} onClick={() => t !== data.type && change({ field: "type", value: t })} />
            ))}
          </div>
          {removed && removed.type === data.type && (
            <div role="status" className="mx-4 mb-2.5 flex items-center gap-2 rounded-sm bg-muted px-2 py-1.5 text-2xs text-muted-foreground">
              ⓘ
              <span>
                Type changed to <b className="font-semibold text-foreground">{removed.type}</b>: <span className="font-mono">{removed.fields.join(", ")}</span> {removed.fields.length > 1 ? "were" : "was"} removed.
              </span>
              <button
                type="button"
                onClick={() => {
                  props.onText(removed.before);
                  setRemoved(null);
                }}
                className="ml-auto inline-flex h-6 cursor-pointer items-center rounded-md border border-input bg-background px-2 text-2xs font-medium text-foreground hover:bg-muted"
              >
                Undo
              </button>
            </div>
          )}
          {data.type === "after" ? (
            <AfterFields data={data} files={props.files} problems={props.problems} triggers={triggers?.triggers ?? null} onChange={change} onOpenFile={props.onOpenFile} />
          ) : (
            sections.get("When")!.map(fieldOf)
          )}
          {data.type === "cron" && data.schedule && <ScheduleReading schedule={data.schedule} />}
          {data.type === "http" && <Address method={String(data.with.method ?? "")} path={String(data.with.path ?? "")} />}
        </FormSection>
        {sections.has("Sign-in") && (
          <FormSection title="Sign-in" summary="with.auth" reveal={at("$.with.auth").length}>
            {sections.get("Sign-in")!.map(fieldOf)}
          </FormSection>
        )}
        <TargetSection data={data} files={props.files} problems={props.problems} at={at} onChange={change} onOpenFile={props.onOpenFile} />
        {order
          .filter((g) => g !== "When" && g !== "Sign-in")
          .map((g) => (
            <FormSection key={g} title={g} defaultOpen={g !== "More"} reveal={problemsOf(g)} summary={sections.get(g)!.map(([n]) => n).join(", ")}>
              {sections.get(g)!.map(fieldOf)}
            </FormSection>
          ))}
      </div>
    </div>
  );
}

function TypeCard(props: { type: string; label: string; text: string; checked: boolean; onClick?: () => void }) {
  return (
    <button
      type="button"
      role="radio"
      aria-checked={props.checked}
      onClick={props.onClick}
      className="group flex cursor-pointer items-start gap-2 rounded-md border border-border bg-background p-2 text-left aria-checked:border-primary aria-checked:ring-1 aria-checked:ring-primary"
    >
      <span
        className={"grid size-6 shrink-0 place-items-center rounded-md " + (props.checked ? "text-tiefe-0" : "bg-muted text-muted-foreground")}
        style={props.checked ? { background: categoryColor.execution } : undefined}
      >
        <TriggerTypeIcon type={props.type} width={14} height={14} />
      </span>
      <span className="min-w-0">
        <b className="block text-xs">{props.label}</b>
        <span className="block text-[10px] leading-snug text-muted-foreground">{props.text}</span>
      </span>
    </button>
  );
}

export { TypeCard as TriggerTypeCard };

/** What the server does next for triggers that look for something new. */
const lookInto: Record<string, string> = { file: "look into the folder", mail: "look into the mailbox" };

const shortId = (id: string) => `${id.slice(0, 5)}…${id.slice(-2)}`;

const dateTime = (iso: string) =>
  new Date(iso).toLocaleString("en-GB", { weekday: "short", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });

/**
 * Next and last run of the saved trigger on the server (GET /triggers); for an after trigger
 * the run it waits for and the run whose end started the last one (mockup S74d).
 */
function ServerState(props: {
  path: string;
  type: string;
  saved: boolean;
  enabled: boolean;
  list: TriggersInfo | null;
  source?: { kind: string; name: string };
  onShowRun?: (id: string) => void;
}) {
  const { list, source } = props;
  if (list?.off) return <OffNote http={props.type === "http"} />;
  const t = list?.triggers.find((x) => x.file === props.path);
  let next: React.ReactNode = null;
  if (!props.saved) next = <span>{source ? "Starts after saving" : "Next run after saving"}</span>;
  else if (!props.enabled) next = <span>Disabled: starts no runs</span>;
  else if (source?.name) {
    next = (
      <span>
        Starts when a run of {source.kind} <b className="font-mono font-semibold text-foreground">{source.name}</b> ends
      </span>
    );
  } else if (t?.next) {
    next = (
      <span>
        Next {lookInto[t.type] ?? "run"} <b className="font-semibold text-foreground">{dateTime(t.next)}</b>
      </span>
    );
  }
  const last = props.saved && t?.last;
  if (!next && !last) return <div className="mb-3" />;
  return (
    <div className="mb-3 ml-12 flex flex-wrap items-center gap-x-4 gap-y-1 text-2xs text-muted-foreground" data-testid="trigger-state">
      {next}
      {last && (
        <span>
          Last run{" "}
          {last.error ? (
            <span className="font-bold text-destructive" title={last.error}>
              ✖
            </span>
          ) : last.skipped ? (
            "skipped"
          ) : (
            <span className="font-bold text-success">✔</span>
          )}{" "}
          {dateTime(last.time)}
          {last.runId && <span className="font-mono"> · {shortId(last.runId)}</span>}
          {last.parent && (
            <>
              {" "}
              after{" "}
              {props.onShowRun ? (
                <button
                  type="button"
                  title={`Show run ${last.parent}`}
                  onClick={() => props.onShowRun!(last.parent!)}
                  className="cursor-pointer border-0 bg-transparent p-0 font-mono text-2xs text-primary underline underline-offset-2"
                >
                  {shortId(last.parent)}
                </button>
              ) : (
                <span className="font-mono">{shortId(last.parent)}</span>
              )}
            </>
          )}
        </span>
      )}
    </div>
  );
}

/** Instead of next and last run while triggers are off in this editor (mockup E37): another server runs them. */
function OffNote(props: { http: boolean }) {
  return (
    <div className="mr-4 mb-3 ml-12 flex items-start gap-2.5 rounded-md border border-border bg-muted px-2.5 py-2 text-xs text-muted-foreground" data-testid="trigger-state">
      <span className="inline-flex size-4.5 shrink-0 items-center justify-center rounded-full border border-border bg-background text-foreground [&_svg]:stroke-[2.4]">
        <PauseIcon width={10} height={10} />
      </span>
      <span>
        <b className="font-semibold text-foreground">Triggers are off in this editor.</b>{" "}
        {props.http
          ? "This editor opens no listener; callers reach the server that runs the triggers, usually the Windows service."
          : "The server that runs them, usually the Windows service, starts this trigger at its times and picks up saved changes without a restart."}{" "}
        Started with <span className="font-mono text-2xs whitespace-nowrap">runnel serve --no-triggers</span> ·{" "}
        <button type="button" onClick={explainTriggersOff} className="cursor-pointer border-0 bg-transparent p-0 text-primary underline underline-offset-2">
          Why?
        </button>
      </span>
    </div>
  );
}

/** The schedule in words and its next times (from the server, mockup E20). */
function ScheduleReading(props: { schedule: { text?: string; next: string[] } }) {
  return (
    <div className="mx-4 -mt-1.5 mb-3 rounded-sm bg-muted px-2.5 py-1.5 text-2xs" data-testid="schedule-reading">
      {props.schedule.text && <b className="font-semibold">{props.schedule.text}</b>}
      <ol className="m-0 mt-1 pl-4 font-mono text-muted-foreground">
        {props.schedule.next.map((n) => (
          <li key={n}>{new Date(n).toLocaleString("en-GB", { weekday: "short", day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit" })}</li>
        ))}
      </ol>
    </div>
  );
}

/** The address callers use (mockup E20, state http), with the listener of the server. */
function Address(props: { method: string; path: string }) {
  const list = useTriggers();
  const http = list?.http;
  if (!props.path) return null;
  if (list?.off) return <OffAddress method={props.method} path={props.path} />;
  const url = (http ?? "") + props.path;
  return (
    <div className="mx-4 mb-3">
      <div className="flex items-center gap-2 rounded-md border border-border bg-muted py-1.5 pr-1.5 pl-2.5 font-mono text-xs" data-testid="trigger-address">
        <span className="font-bold text-primary">{props.method || "?"}</span>
        <span className="min-w-0 truncate">{url}</span>
        <button
          type="button"
          onClick={() => void navigator.clipboard?.writeText(url)}
          className="ml-auto inline-flex h-6 shrink-0 cursor-pointer items-center gap-1 rounded-md border border-input bg-background px-2 font-sans text-2xs font-medium hover:bg-muted"
        >
          <CopyIcon width={12} height={12} />
          Copy
        </button>
      </div>
      <div className="mt-1 text-2xs text-muted-foreground">
        {http ? "The address callers use; the listener is set when the server starts (--triggers)" : "The listener of HTTP triggers is not open; the server opens it when it starts with an HTTP trigger"}
      </div>
    </div>
  );
}

/** The address while triggers are off (mockup E37, state http): the listener is that of the service. */
function OffAddress(props: { method: string; path: string }) {
  return (
    <div className="mx-4 mb-3">
      <div className="flex items-center gap-2 rounded-md border border-border bg-muted py-1.5 pr-1.5 pl-2.5 font-mono text-xs" data-testid="trigger-address">
        <span className="font-bold text-primary">{props.method || "?"}</span>
        <span className="text-muted-foreground">&lt;listener of the service&gt;</span>
        <span className="min-w-0 truncate">{props.path}</span>
      </div>
      <div className="mt-1 text-2xs text-muted-foreground">
        The listener is set where the triggers run (<span className="font-mono">runnel service install --triggers</span>)
      </div>
    </div>
  );
}

type AuthVariant = "" | "none" | "token" | "hmac" | "other";

/** Which variant of auth the file has; "other" for shapes the form does not show. */
function authVariant(v: unknown): AuthVariant {
  if (v === undefined || v === null) return "";
  if (typeof v !== "object" || Array.isArray(v)) return "none";
  if ("token" in v) return "token";
  const hmac = (v as Record<string, unknown>).hmac;
  return Object.keys(v).length === 1 && hmac && typeof hmac === "object" && !Array.isArray(hmac) ? "hmac" : "other";
}

const authLabel: Record<string, string> = { none: "none", token: "token", hmac: "signature" };

/**
 * auth of an HTTP trigger (mockups E20, E24): none, a token as a secret field (S39f) or a
 * signature (hmac, S38d). Another variant replaces the whole block, with Undo.
 */
function AuthField(props: {
  name: string;
  value: unknown;
  problems: Problem[];
  text: string;
  onChange: (c: FieldChange) => Promise<unknown>;
  onText: (text: string) => void;
}) {
  const variant = authVariant(props.value);
  const auth = variant === "token" || variant === "hmac" ? (props.value as Record<string, unknown>) : null;
  // The variant just replaced, with the text before it for Undo.
  const [switched, setSwitched] = useState<{ from: AuthVariant; to: AuthVariant; before: string } | null>(null);
  const [list, setList] = useState(false);
  const [focus, setFocus] = useState<string | null>(null);
  const focused = useCallback(() => setFocus(null), []);
  if (variant === "other") {
    return (
      <Field label="Caller signs in with" fieldKey="with.auth" required problems={props.problems}>
        {() => <p className="m-0 rounded-md bg-muted px-2 py-1.5 text-2xs text-muted-foreground">Lists and nested values are changed in the YAML view.</p>}
      </Field>
    );
  }
  const own = variant === "token" ? ["$.with.auth.token"] : variant === "hmac" ? signaturePaths(auth?.hmac, list) : [];
  const choose = (to: AuthVariant) => {
    const before = props.text;
    const c: FieldChange =
      to === "token"
        ? { field: "with.auth", map: [{ key: "token", value: `\${secret:${props.name}-token}` }] }
        : to === "hmac"
          ? { field: "with.auth", map: [{ key: "hmac", value: [{ key: "secret", value: `\${secret:${props.name}-hmac}` }] }] }
          : { field: "with.auth", value: to === "none" ? "none" : null };
    setList(false);
    void props.onChange(c).then((r) => {
      setSwitched(r && variant !== "" && to !== "" ? { from: variant, to, before } : null);
      if (r && to === "hmac") setFocus("with.auth.hmac.header");
    });
  };
  return (
    <>
      <Field label="Caller signs in with" fieldKey="with.auth" required problems={props.problems.filter((p) => !own.includes(p.path ?? ""))}>
        {(f) => (
          <>
            <select id={f.id} value={variant} onChange={(e) => choose(e.target.value as AuthVariant)} className={inputClass(f.invalid) + " cursor-pointer"}>
              <option value="">Not set</option>
              <option value="token">Token (Authorization: Bearer)</option>
              {/* The short text in the list only: chosen, the field reads "Signature (HMAC)" (mockup E24). */}
              <option value="hmac">{variant === "hmac" ? "Signature (HMAC)" : "Signature (HMAC) – the caller signs the body with a shared secret"}</option>
              <option value="none">None – only on this computer or in a trusted network</option>
            </select>
            {variant === "hmac" && <SignatureHelp />}
          </>
        )}
      </Field>
      {switched && switched.to === variant && (
        <div role="status" className="mx-4 -mt-1 mb-2.5 flex items-start gap-2 rounded-sm bg-muted px-2 py-1.5 text-2xs text-muted-foreground">
          ⓘ
          <span>
            Sign-in changed to <b className="font-semibold text-foreground">{authLabel[switched.to]}</b>: <span className="font-mono">{switched.from}</span> was
            removed.{switched.to === "hmac" && " Enter the header and the settings from the documentation of the caller."}
          </span>
          <button
            type="button"
            onClick={() => {
              props.onText(switched.before);
              setSwitched(null);
            }}
            className="ml-auto inline-flex h-6 shrink-0 cursor-pointer items-center rounded-md border border-input bg-background px-2 text-2xs font-medium text-foreground hover:bg-muted"
          >
            Undo
          </button>
        </div>
      )}
      {variant === "token" && (
        <Field label="Token" fieldKey="with.auth.token" problems={props.problems.filter((p) => p.path === "$.with.auth.token")} help="The caller sends it as Authorization: Bearer; use ${secret:NAME}">
          {(f) => <SecretInput id={f.id} invalid={f.invalid} value={String(auth?.token ?? "")} onChange={(v) => void props.onChange({ field: "with.auth", map: [{ key: "token", value: v ?? "" }] })} />}
        </Field>
      )}
      {variant === "hmac" && (
        <SignatureFields hmac={auth?.hmac} problems={props.problems} list={list} onList={setList} focus={focus} onFocused={focused} onChange={(c) => void props.onChange(c)} />
      )}
    </>
  );
}

/** Target, environment and the parameters of the target (mockup E20). */
function TargetSection(props: {
  data: TriggerData;
  files: Set<string>;
  problems: Problem[];
  at: (path: string) => Problem[];
  onChange: (c: FieldChange) => void;
  onOpenFile?: (path: string) => void;
}) {
  const { data } = props;
  const vars = useVariables(null);
  // The trigger names a workflow or pipeline (ADR 0032); its file comes from the files of the project.
  const kind = data.workflow ? "workflow" : data.pipeline ? "pipeline" : null;
  const name = data.workflow || data.pipeline || "";
  const targetFile = kind ? blocksOf(props.files, kind).find((b) => b.name === name)?.path : undefined;
  const params = useTargetParameters(targetFile ?? "");
  const choices = targetChoices(props.files);
  const value = kind ? `${kind}:${name}` : "";
  // A name that is no workflow or pipeline of the project stays selectable, so that its problem shows here.
  const unknown = kind !== null && !choices.some((c) => c.value === value);
  const envs = vars?.environments ?? [];
  // Parameters of the target, then those given here that it does not declare.
  const rows: { name: string; info?: Parameter }[] = (params ?? []).map((p) => ({ name: p.name, info: p }));
  for (const n of Object.keys(data.params)) if (!rows.some((r) => r.name === n)) rows.push({ name: n });
  const fromPath = new Set([...String(data.with.path ?? "").matchAll(/\{([A-Za-z_][A-Za-z0-9_]*)\}/g)].map((m) => m[1]));
  const fileParam = data.type === "file" ? String(data.with.param ?? "") : "";
  return (
    <FormSection title="Target" summary={name} reveal={["workflow", "pipeline", "environment", "params"].flatMap((f) => props.at(`$.${f}`)).length}>
      <div className="grid grid-cols-[1fr_180px]">
        <Field label="Starts" fieldKey={kind ?? "workflow"} required problems={[...props.at("$.workflow"), ...props.at("$.pipeline")]}>
          {(f) => (
            <div className="flex gap-1.5">
              <select
                id={f.id}
                value={value}
                onChange={(e) => {
                  const [k, n] = splitTarget(e.target.value);
                  props.onChange({ field: k, value: n });
                }}
                className={inputClass(f.invalid, true) + " cursor-pointer"}
              >
                {!kind && <option value="">Choose a workflow or pipeline</option>}
                {unknown && <option value={value}>{name} (not found)</option>}
                <TargetOptions choices={choices} />
              </select>
              {props.onOpenFile && targetFile && (
                <button
                  type="button"
                  onClick={() => props.onOpenFile!(targetFile)}
                  className="inline-flex h-7.5 shrink-0 cursor-pointer items-center rounded-md border border-input bg-background px-2 text-2xs font-medium hover:bg-muted"
                >
                  Open
                </button>
              )}
            </div>
          )}
        </Field>
        <Field label="Environment" fieldKey="environment" problems={props.at("$.environment")} help={vars?.defaultEnvironment ? `Empty: the default environment (${vars.defaultEnvironment})` : "Empty: the default environment"}>
          {(f) => (
            <select id={f.id} value={data.environment ?? ""} onChange={(e) => props.onChange({ field: "environment", value: e.target.value || null })} className={inputClass(f.invalid, true) + " cursor-pointer"}>
              <option value="">Default</option>
              {[...new Set([...envs, ...(data.environment ? [data.environment] : [])])].map((e) => (
                <option key={e} value={e}>
                  {blockLabelOf("environment", e, props.files)}
                </option>
              ))}
            </select>
          )}
        </Field>
      </div>
      <div className="mb-3 px-4" data-field="params">
        <div className="mb-1 flex items-baseline text-xs font-medium">
          Parameters
          <span className="ml-auto font-mono text-[10px] font-normal text-muted-foreground">params</span>
        </div>
        {rows.length === 0 ? (
          <div className="text-2xs text-muted-foreground">{params === null ? "Loading the parameters of the target…" : "The target has no parameters."}</div>
        ) : (
          <table className="w-full border-collapse text-xs" aria-label="Parameters">
            <thead>
              <tr className="text-left text-[10px] text-muted-foreground">
                <th className="w-40 px-1.5 pb-1 font-semibold">Parameter of the target</th>
                <th className="px-1.5 pb-1 font-semibold">Value</th>
              </tr>
            </thead>
            <tbody>
              {rows.map(({ name, info }) => {
                const value = data.params[name];
                const source = fromPath.has(name) ? "from the path" : name === fileParam ? "the path of the file" : "";
                const problems = props.problems.filter((p) => p.path === `$.params.${name}`);
                const missing = info?.required && value === undefined && !source && data.type !== "http";
                return (
                  <tr key={name} className={"border-t border-border " + (missing ? "bg-warning-soft" : "")} data-param={name}>
                    <td className="px-1.5 py-1 align-middle font-mono font-medium">
                      {name}
                      <small className="block font-sans text-[10px] font-normal text-muted-foreground">
                        {info ? [info.type ?? "string", info.required ? "required" : info.default !== undefined ? `default ${info.default}` : ""].filter(Boolean).join(" · ") : "not a parameter of the target"}
                      </small>
                    </td>
                    <td className="px-1.5 py-1">
                      {source && value === undefined ? (
                        <span className="text-muted-foreground">{source}</span>
                      ) : (
                        <TextInput
                          id={`param-${name}`}
                          name={name}
                          invalid={problems.length > 0}
                          mono
                          value={value === undefined || value === null ? "" : String(value)}
                          placeholder={info?.default !== undefined ? String(info.default) : ""}
                          onCommit={(v) => props.onChange({ field: `params.${name}`, value: v === "" ? null : v })}
                        />
                      )}
                      {problems.map((p, i) => (
                        <div key={i} role="alert" className="mt-0.5 text-2xs text-destructive">
                          ✖ {p.message}
                        </div>
                      ))}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}
        {name && (
          <div className="mt-1 text-2xs text-muted-foreground">
            The parameters of {name}; empty: its default.
            {(data.type === "after" || data.type === "mail") && (
              <>
                {" "}
                In {data.type === "after" ? "an after" : "a mail"} trigger <span className="font-mono">{"{{ … }}"}</span> may use{" "}
                <span className="font-mono">{data.type === "after" ? "trigger.run" : "trigger.mail"}</span>, {data.type === "after" ? "the run that ended" : "the new mail"}; with{" "}
                <b className="font-semibold">Run</b> of the trigger it is <span className="font-mono">nil</span>.
              </>
            )}
          </div>
        )}
      </div>
    </FormSection>
  );
}

/** The parameters the saved target declares (from /validate); null while loading. */
function useTargetParameters(target: string): Parameter[] | null {
  const [params, setParams] = useState<Parameter[] | null>(null);
  useEffect(() => {
    let live = true;
    setParams(null);
    if (!target) return setParams([]);
    validate(target).then(
      (v) => live && setParams(graphOf(v)?.parameters ?? []),
      () => live && setParams([]),
    );
    return () => {
      live = false;
    };
  }, [target]);
  return params;
}
