import { useEffect, useRef, useState } from "react";
import { categoryColor } from "../catalog";
import { environmentOptions, useProjectFiles, type Block } from "../files";
import { useForm, useFormChange, type FieldChange, type RunEdit, type SettingsData } from "../forms";
import { missingIn, useSecrets, useVariables, type VariableInfo } from "../reference";
import type { Problem } from "../workflow";
import { LinesIcon, PlusIcon, ProjectIcon, TrashIcon } from "./Icons";
import { FormHead, NoForm } from "./FormHead";
import { FormSection } from "./FormSection";
import { Field, TextInput } from "./properties/controls";
import { OnErrorField } from "./properties/FileProperties";
import { JoinSymbol, joinModes } from "../join";
import { ServicesSection } from "./Services";
import { SecretsBadges, SecretsOverview, SecretsReadOnly } from "./SecretsOverview";
import { validNames } from "../rules";
import { Button, IconButton } from "./ui/Button";
import { TextField } from "./ui/fields";
import type { Option } from "./ui/options";
import { Select } from "./ui/Select";

/**
 * An environment or project.yaml as a form (mockup E20, states "environment" and
 * "project"): variables as a table with the value of the other level, the secret store
 * as a choice, the secrets of secretStore: inline only by name. Each change goes through
 * POST /forms/edit, which changes only its line.
 */

/** How many problems are at one of the paths or below it. */
const under = (problems: Problem[], ...paths: string[]) => problems.filter((x) => paths.some((p) => x.path === p || x.path?.startsWith(p + "."))).length;

/** The secret stores that can be set, with what they mean (ADR 0022); shared follows with S39e (R5a). */
const stores: Option[] = [
  { value: "env", label: "env", hint: "environment variables of the computer" },
  { value: "inline", label: "inline", hint: "secrets: in this file, plain text" },
  { value: "local", label: "local", hint: "local secret store of the computer (runnel secret set)" },
];

/** The choices of settings.defaultJoin with symbol and short text, and a sentence for each mode (mockup E26). */
const joinChoices: Option[] = [
  { value: "all", label: "∧ all", hint: "every incoming link decided" },
  { value: "allSucceeded", label: "∧✔ allSucceeded", hint: "every incoming link followed, else skipped" },
  { value: "first", label: "∨ first", hint: "the first link that arrives" },
  { value: "each", label: "⇉ each", hint: "once for each link" },
];
const joinExplained: Record<string, string> = {
  all: "Waits until every incoming link is decided; starts if at least one was followed.",
  allSucceeded: "Starts only if every incoming link was followed. If one is not (e.g. its source failed), the action is skipped.",
  first: "Starts on the first incoming link that is followed.",
  each: "Runs once for each incoming link that is followed.",
};

export function SettingsForm(props: {
  kind: "environment" | "project";
  path: string;
  text: string;
  /** Whether the text is saved: the variables of the other files come from the saved files. */
  saved: boolean;
  projectDir?: string | null;
  problems: Problem[];
  /** Workflows of the project, for settings.onError of project.yaml (S72b). */
  workflows?: Block[];
  runEdit: RunEdit;
  onError: (message: string) => void;
}) {
  const { kind, path, text, onError } = props;
  const form = useForm(path, text);
  const data = form === undefined ? undefined : ((kind === "project" ? form?.project : form?.environment) ?? null);
  const vars = useVariables();
  // All secrets of the project in the form of project.yaml (mockup S39f).
  const secrets = useSecrets(kind === "project" ? "" : null);
  // Counts how often a field elsewhere asked for all secrets: opens their section.
  const [asked, setAsked] = useState(0);
  const apply = useFormChange(path, props.runEdit, onError);
  const change = (c: FieldChange) => apply(c).then(() => undefined);

  if (data === undefined) return <div className="flex-1" aria-busy="true" />;
  if (data === null) {
    return (
      <NoForm>The {kind === "project" ? "project file" : "environment"} cannot be read as a form; change it in the YAML view.</NoForm>
    );
  }
  const env = kind === "environment" ? data.name : null;
  const at = (p: string) => props.problems.filter((x) => x.path === p);
  const info = new Map((vars?.variables ?? []).map((v) => [v.name, v]));

  return (
    <div className="flex-1 overflow-auto bg-background" data-testid="settings-form">
      <div className="mx-auto max-w-170 px-7 pt-4 pb-10">
        <FormHead
          icon={env ? <LinesIcon width={18} height={18} /> : <ProjectIcon width={18} height={18} />}
          color={categoryColor[env ? "general" : "flow"]}
          name={data.name}
          kind={
            env ? (
              `Environment${vars?.defaultEnvironment === env ? " · the default environment" : ""}`
            ) : (
              <>
                Project
                {props.projectDir && (
                  <>
                    {" "}
                    · <span className="font-mono">{props.projectDir}</span>
                  </>
                )}
              </>
            )
          }
          description={data.description}
          placeholder={env ? "What the environment is for, e.g. the production server" : "What the project does"}
          onChange={change}
        />

        <FormSection title={env ? "Environment" : "Project"} reveal={under(props.problems, "$.name", "$.defaultEnvironment", "$.settings.onError")}>
          {env ? (
            <Field label="Name" fieldKey="name" help="The name of the file; rename it in the explorer">
              {() => <div className="flex h-7.5 items-center rounded-md border border-dashed border-border px-2 font-mono text-xs text-muted-foreground">{env}</div>}
            </Field>
          ) : (
            <ProjectFields data={data} environments={vars?.environments ?? []} workflows={props.workflows ?? []} problems={props.problems} onChange={change} />
          )}
        </FormSection>

        <Variables data={data} env={env} info={info} environments={vars?.environments ?? []} problems={props.problems} onChange={change} />

        <FormSection
          title="Secrets"
          reveal={under(props.problems, "$.secretStore", "$.secrets") + asked}
          count={env ? data.secrets.length || undefined : secrets?.secrets.length}
          right={env ? undefined : <SecretsBadges info={secrets} />}
        >
          {!env && <SecretsReadOnly info={secrets} />}
          <Field
            label="Secret store"
            fieldKey="secretStore"
            problems={at("$.secretStore")}
            help={env ? `Where \${secret:NAME} is read from with ${env}; empty: that of project.yaml` : "For all environments that set none; empty: the local secret store (runnel secret set)"}
          >
            {(f) => (
              <Select
                id={f.id}
                labelledBy={f.labelId}
                invalid={f.invalid}
                value={data.secretStore ?? ""}
                options={[{ value: "", label: env ? "As in project.yaml" : "Not set (local)" }, ...stores]}
                onChange={(v) => void change({ field: "secretStore", value: v || null })}
              />
            )}
          </Field>
          {(data.secrets.length > 0 || data.secretStore === "inline") && <InlineSecrets data={data} file={env ? "this environment" : "project.yaml"} onChange={change} />}
          {!env && <SecretsOverview info={secrets} onShow={() => setAsked((n) => n + 1)} />}
        </FormSection>

        {!env && (
          <FormSection
            title="Defaults and limits"
            defaultOpen={false}
            summary="settings.defaultJoin, settings.maxConcurrentRuns"
            reveal={under(props.problems, "$.settings.defaultJoin", "$.settings.maxConcurrentRuns")}
          >
            <ProjectDefaults data={data} problems={props.problems} onChange={change} onError={onError} />
          </FormSection>
        )}

        {!env && <HistorySection data={data} problems={props.problems} onChange={change} onError={onError} />}

        {!env && <ServicesSection variables={vars} />}
      </div>
    </div>
  );
}

/** The fields of project.yaml at the top: name, default environment and settings.onError (S72b). */
function ProjectFields(props: { data: SettingsData; environments: string[]; workflows: Block[]; problems: Problem[]; onChange: (c: FieldChange) => Promise<void> }) {
  const { data } = props;
  const change = props.onChange;
  const files = useProjectFiles();
  const at = (p: string) => props.problems.filter((x) => x.path === p);
  return (
    <>
      <Field label="Name" fieldKey="name" required problems={at("$.name")}>
        {(f) => <TextInput {...f} mono value={data.name} onCommit={(v) => v.trim() && void change({ field: "name", value: v.trim() })} />}
      </Field>
      <Field label="Default environment" fieldKey="defaultEnvironment" problems={at("$.defaultEnvironment")} help="Used when a run names none">
        {(f) => (
          <Select
            id={f.id}
            labelledBy={f.labelId}
            invalid={f.invalid}
            value={data.defaultEnvironment ?? ""}
            options={[{ value: "", label: "None" }, ...environmentOptions(props.environments, data.defaultEnvironment, files)]}
            onChange={(v) => void change({ field: "defaultEnvironment", value: v || null })}
          />
        )}
      </Field>
      <OnErrorField
        kind="project"
        value={typeof data.settings?.onError === "string" ? data.settings.onError : undefined}
        choices={{ workflows: props.workflows }}
        problems={at("$.settings.onError")}
        onSet={(value) => void change({ field: "settings.onError", value })}
      />
    </>
  );
}

/** The defaults and limits of project.yaml: settings.defaultJoin with its modes (mockup E26) and settings.maxConcurrentRuns. */
function ProjectDefaults(props: { data: SettingsData; problems: Problem[]; onChange: (c: FieldChange) => Promise<void>; onError: (message: string) => void }) {
  const { data, onError } = props;
  const change = props.onChange;
  const at = (p: string) => props.problems.filter((x) => x.path === p);
  return (
    <>
      <Field label="Join of all workflows" fieldKey="settings.defaultJoin" problems={at("$.settings.defaultJoin")}>
        {(f) => (
          <>
            <Select
              id={f.id}
              labelledBy={f.labelId}
              invalid={f.invalid}
              value={String(data.settings?.defaultJoin ?? "")}
              options={[{ value: "", label: "Not set (all)" }, ...joinChoices]}
              onChange={(v) => void change({ field: "settings.defaultJoin", value: v || null })}
            />
            <div className="mt-1 text-2xs text-muted-foreground">When an action with several incoming links starts, if it sets no join</div>
            {/* The four modes, one sentence each (mockup E26, state project). */}
            <div className="mt-1.5 rounded-md bg-muted px-2.5 py-2 text-2xs text-muted-foreground">
              <table data-testid="join-modes" className="w-full border-collapse">
                <tbody>
                  {joinModes.map((m) => (
                    <tr key={m}>
                      <td className="py-0.5 pr-2 align-top font-mono whitespace-nowrap text-foreground">
                        <span className="inline-flex min-w-5.5 justify-center">
                          <JoinSymbol mode={m} />
                        </span>
                        {m}
                      </td>
                      <td className="py-0.5 pr-2 align-top">{joinExplained[m]}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <div className="mt-1 text-2xs text-muted-foreground">
              Applies to all workflows of the project; an action with its own <span className="font-mono">join</span> keeps it.
            </div>
          </>
        )}
      </Field>
      <Field label="Runs at the same time" fieldKey="settings.maxConcurrentRuns" problems={at("$.settings.maxConcurrentRuns")} help="Most runs of the project on the server; empty or 0: no limit">
        {(f) => (
          <TextInput
            {...f}
            mono
            value={data.settings?.maxConcurrentRuns === undefined ? "" : String(data.settings.maxConcurrentRuns)}
            placeholder="0"
            onCommit={(v) => {
              const n = Number(v.trim());
              if (v.trim() === "") void change({ field: "settings.maxConcurrentRuns", value: null });
              else if (Number.isInteger(n) && n >= 0) void change({ field: "settings.maxConcurrentRuns", value: n });
              else onError("Runs at the same time: enter a whole number, 0 for no limit");
            }}
          />
        )}
      </Field>
    </>
  );
}

/**
 * settings.history of project.yaml (S26b, S26c) in the form (S26e1): which runs of runnel run
 * are kept and how long ended runs stay. The three fields are written together as a mapping;
 * all empty removes it.
 */
type HistoryValues = { cli?: string; keepDays?: number; maxRuns?: number };

function HistorySection(props: { data: SettingsData; problems: Problem[]; onChange: (c: FieldChange) => Promise<void>; onError: (message: string) => void }) {
  const h = (props.data.settings?.history ?? {}) as HistoryValues;
  // The values with the changes not yet answered by the server: a change right after
  // another one keeps the first.
  const latest = useRef(h);
  const stored = props.data.settings?.history;
  useEffect(() => {
    latest.current = (stored ?? {}) as HistoryValues;
  }, [stored]);
  const at = (p: string) => props.problems.filter((x) => x.path === p || !!x.path?.startsWith(p + "."));
  const set = (key: keyof HistoryValues, value: string | number | undefined) => {
    const next = { ...latest.current, [key]: value };
    latest.current = next;
    const map = (["cli", "keepDays", "maxRuns"] as const).filter((k) => next[k] !== undefined && next[k] !== "").map((k) => ({ key: k, value: next[k]! }));
    void props.onChange(map.length > 0 ? { field: "settings.history", map } : { field: "settings.history", value: null });
  };
  const number = (key: "keepDays" | "maxRuns", label: string, max: number) => (v: string) => {
    const n = Number(v.trim());
    if (v.trim() === "") set(key, undefined);
    else if (Number.isInteger(n) && n >= 1 && n <= max) set(key, n);
    else props.onError(`${label}: enter a whole number from 1 to ${max.toLocaleString("en-US")}`);
  };
  return (
    // Open when project.yaml sets something.
    <FormSection title="Run history" defaultOpen={stored !== undefined} summary="settings.history" reveal={under(props.problems, "$.settings.history")}>
      <Field label="Runs of runnel run" fieldKey="settings.history.cli" problems={at("$.settings.history.cli")} help="Which runs started on the command line are kept; --history overrides it">
        {(f) => (
          <Select
            id={f.id}
            labelledBy={f.labelId}
            invalid={f.invalid}
            value={h.cli ?? ""}
            options={[
              { value: "", label: "Not set (all)" },
              { value: "all", label: "all", hint: "every run" },
              { value: "errors", label: "errors", hint: "only failed runs" },
              { value: "none", label: "none", hint: "no runs" },
            ]}
            onChange={(v) => set("cli", v || undefined)}
          />
        )}
      </Field>
      <Field label="Keep for days" fieldKey="settings.history.keepDays" problems={at("$.settings.history.keepDays")} help="Ended runs older than this are removed; empty: 30">
        {(f) => <TextInput {...f} mono value={h.keepDays === undefined ? "" : String(h.keepDays)} placeholder="30" onCommit={number("keepDays", "Keep for days", 3650)} />}
      </Field>
      <Field label="Most runs" fieldKey="settings.history.maxRuns" problems={at("$.settings.history.maxRuns")} help="Only the newest ended runs are kept; empty: 10,000">
        {(f) => <TextInput {...f} mono value={h.maxRuns === undefined ? "" : String(h.maxRuns)} placeholder="10000" onCommit={number("maxRuns", "Most runs", 1_000_000)} />}
      </Field>
    </FormSection>
  );
}

const uses = (v: VariableInfo | undefined) => {
  const n = v?.uses.filter((u) => !u.parameter).length ?? 0;
  return n === 1 ? "1 use" : `${n} uses`;
};

/** Variables as a table (mockup E20): the value here, beside it the other level. */
function Variables(props: {
  data: SettingsData;
  env: string | null;
  info: Map<string, VariableInfo>;
  environments: string[];
  problems: Problem[];
  onChange: (c: FieldChange) => Promise<void>;
}) {
  const { data, env, info } = props;
  const [adding, setAdding] = useState<string | null>(null);
  const names = Object.keys(data.variables);
  // Used, but set neither here nor elsewhere for this level.
  const missing = [...info.values()].filter((v) => !(v.name in data.variables) && (env ? missingIn(v, env) : !v.project && props.environments.every((e) => !v.environments[e]) && v.uses.some((u) => !u.parameter && !u.default)));
  const inherited = env ? [...info.values()].filter((v) => v.project && !(v.name in data.variables)).map((v) => v.name) : [];
  const addName = adding?.trim() ?? "";
  const addProblem = addName === "" ? null : !validNames.variable.test(addName) ? "Use letters, digits and “_”, not starting with a digit" : addName in data.variables ? `${addName} is already set` : null;
  const add = () => {
    if (!addName || addProblem) return;
    void props.onChange({ field: `variables.${addName}`, value: "" }).then(() => setAdding(null));
  };
  return (
    <FormSection title="Variables" count={names.length} reveal={under(props.problems, "$.variables")}>
      <div className="mb-3 px-4" data-field="variables">
        {names.length + missing.length > 0 && (
          <table className="mb-1.5 w-full border-collapse text-xs" aria-label="Variables">
            <thead>
              <tr className="text-left text-2xs text-muted-foreground">
                <th className="w-37.5 px-1.5 pb-1 font-semibold">Name</th>
                <th className="px-1.5 pb-1 font-semibold">{env ? `Value in ${env}` : "Value"}</th>
                <th className="w-42.5 px-1.5 pb-1 font-semibold">{env ? "project.yaml" : "Overridden in"}</th>
                <th className="w-7" />
              </tr>
            </thead>
            <tbody>
              {names.map((n) => {
                const v = info.get(n);
                const problems = props.problems.filter((p) => p.path === `$.variables.${n}`);
                const over = env ? null : props.environments.filter((e) => v?.environments[e]);
                return (
                  <tr key={n} className="border-t border-border" data-variable={n}>
                    <td className="px-1.5 py-1 font-mono font-medium">
                      {n}
                      <small className="block font-sans text-2xs font-normal text-muted-foreground">{uses(v)}</small>
                    </td>
                    <td className="px-1.5 py-1">
                      <TextInput id={`variable-${n}`} name={n} invalid={problems.length > 0} mono value={String(data.variables[n] ?? "")} onCommit={(value) => void props.onChange({ field: `variables.${n}`, value })} />
                      {problems.map((p, i) => (
                        <div key={i} role="alert" className="mt-0.5 text-2xs text-status-failed">
                          ✖ {p.message}
                        </div>
                      ))}
                    </td>
                    <td className="px-1.5 py-1 font-mono text-2xs text-muted-foreground">
                      {env ? (
                        v?.project ? (
                          <>
                            <s>{v.project.value}</s> <Tag>overridden</Tag>
                          </>
                        ) : (
                          "–"
                        )
                      ) : over && over.length > 0 ? (
                        over.map((e) => <Tag key={e}>{e}</Tag>)
                      ) : (
                        "–"
                      )}
                    </td>
                    <td className="px-1.5 py-1 text-right">
                      <IconButton label={`Remove ${n}`} onClick={() => void props.onChange({ field: `variables.${n}`, value: null })}>
                        <TrashIcon width={13} height={13} />
                      </IconButton>
                    </td>
                  </tr>
                );
              })}
              {missing.map((v) => (
                <tr key={v.name} className="border-t border-border bg-warning-soft" data-variable={v.name}>
                  <td className="px-1.5 py-1 font-mono font-medium text-warning">
                    {v.name}
                    <small className="block font-sans text-2xs font-normal text-muted-foreground">{uses(v)} · not set</small>
                  </td>
                  <td className="px-1.5 py-1" colSpan={3}>
                    <Button small icon={<PlusIcon width={12} height={12} />} onClick={() => void props.onChange({ field: `variables.${v.name}`, value: "" })}>
                      {env ? `Set for ${env}` : "Set in project.yaml"}
                    </Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        {adding === null ? (
          <Button kind="link" icon={<PlusIcon width={13} height={13} />} onClick={() => setAdding("")}>
            Add variable
          </Button>
        ) : (
          <div className="flex items-center gap-2">
            <TextField
              autoFocus
              code
              invalid={!!addProblem}
              aria-label="Name of the new variable"
              value={adding}
              placeholder="NAME"
              onChange={(e) => setAdding(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") add();
                if (e.key === "Escape") setAdding(null);
              }}
              className="max-w-55"
            />
            <Button disabled={!addName || !!addProblem} onClick={add}>
              Add
            </Button>
            {addProblem && <span className="text-2xs text-status-failed">✖ {addProblem}</span>}
          </div>
        )}
        {inherited.length > 0 && (
          <div className="mt-1 text-2xs text-muted-foreground">
            Variables of project.yaml that {env} does not set apply unchanged: <span className="font-mono">{inherited.join(", ")}</span>
          </div>
        )}
      </div>
    </FormSection>
  );
}

function Tag(props: { children: React.ReactNode }) {
  return <span className="mr-1 inline-flex h-4.5 items-center rounded-full bg-expression-soft px-1.5 font-sans text-2xs font-semibold text-expression">{props.children}</span>;
}

/** The secrets of secretStore: inline – names only, values are never shown (mockup E20). */
function InlineSecrets(props: { data: SettingsData; file: string; onChange: (c: FieldChange) => Promise<void> }) {
  const [adding, setAdding] = useState<{ name: string; value: string } | null>(null);
  const valid = adding !== null && validNames.configKey.test(adding.name) && !props.data.secrets.includes(adding.name) && adding.value !== "";
  return (
    <div className="mb-3 px-4" data-field="secrets">
      <div className="mb-1 flex items-baseline text-xs font-medium">
        Secrets in {props.file}
        <span className="ml-auto font-mono text-2xs font-normal text-muted-foreground">secrets</span>
      </div>
      {props.data.secrets.length > 0 && (
        <table className="mb-1.5 w-full border-collapse text-xs" aria-label="Secrets">
          <tbody>
            {props.data.secrets.map((n) => (
              <tr key={n} className="border-t border-border" data-secret={n}>
                <td className="w-37.5 px-1.5 py-1 font-mono font-medium">{n}</td>
                <td className="px-1.5 py-1">
                  <div className="flex h-6.5 items-center rounded-md border border-input bg-muted px-2 font-mono text-xs text-muted-foreground">
                    ••••••••<span className="ml-auto font-sans text-2xs">hidden in the form</span>
                  </div>
                </td>
                <td className="w-7 px-1.5 py-1 text-right">
                  <IconButton label={`Remove secret ${n}`} onClick={() => void props.onChange({ field: `secrets.${n}`, value: null })}>
                    <TrashIcon width={13} height={13} />
                  </IconButton>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {props.data.secrets.length > 0 && (
        <div role="note" className="mb-1.5 flex gap-1.5 rounded-sm bg-danger-soft px-2 py-1.5 text-2xs text-status-failed">
          ⚠
          <span>
            <b className="font-semibold text-foreground">Plain text in {props.file}.</b> The values are in the file and in Git; use them only for development. The form shows names only.
          </span>
        </div>
      )}
      {adding === null ? (
        <Button kind="link" icon={<PlusIcon width={13} height={13} />} onClick={() => setAdding({ name: "", value: "" })}>
          Add secret
        </Button>
      ) : (
        <div className="flex items-center gap-2">
          <TextField autoFocus code aria-label="Name of the new secret" placeholder="name" value={adding.name} onChange={(e) => setAdding({ ...adding, name: e.target.value.trim() })} className="max-w-45" />
          <TextField
            code
            type="password"
            autoComplete="off"
            aria-label="Value of the new secret"
            placeholder="value"
            value={adding.value}
            onChange={(e) => setAdding({ ...adding, value: e.target.value })}
          />
          <Button disabled={!valid} onClick={() => void props.onChange({ field: `secrets.${adding.name}`, value: adding.value }).then(() => setAdding(null))}>
            Add
          </Button>
        </div>
      )}
    </div>
  );
}
