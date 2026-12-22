import type { ReactNode } from "react";
import { blockKindOf } from "../../files";
import { fillName, nextName, programSteps, type TemplateDetail, type TemplateResult } from "../../templates";
import { ConnectionIcon, KeyIcon, ProjectIcon, TerminalIcon, TriggerIcon } from "../Icons";

/** The check of the name: by the server (dryRun), or why it cannot ask. */
export type NameCheck = { state: "checking" } | { state: "invalid" } | { state: "done"; result: TemplateResult } | { state: "error"; message: string };

const badge = (tone: "ok" | "warn" | "new" | "plain") =>
  "inline-flex h-5 items-center gap-1 rounded-full px-2 text-2xs font-semibold whitespace-nowrap " +
  (tone === "ok" ? "bg-success-soft text-success" : tone === "warn" ? "bg-warning-soft text-warning" : tone === "new" ? "bg-accent text-accent-foreground" : "bg-secondary text-secondary-foreground");

/** The value of a top-level field, e.g. type: http, read line by line. */
const field = (content: string, name: string) => new RegExp(`^${name}:\\s*["']?([\\w.-]+)`, "m").exec(content)?.[1] ?? "";

/**
 * The right column of the dialog (mockup E32b): the name with the server's check, then
 * what the template needs – variables, secrets, connections, triggers and programs.
 */
export function TemplateSetup(props: { template: TemplateDetail; name: string; onName: (name: string) => void; check: NameCheck | null; onEnter: () => void }) {
  const { template: t, name, check } = props;
  const conflicts = check?.state === "done" ? (check.result.conflicts ?? []) : [];
  const bad = check?.state === "invalid" || conflicts.length > 0 || check?.state === "error";
  const folder = folderOf(t, name);
  const nameOf = (path: string) => {
    const base = fillName(path, name);
    return base.slice(base.lastIndexOf("/") + 1).replace(/\.[a-z]+\.yaml$/, "");
  };
  const connections = t.files.filter((f) => blockKindOf(f.path) === "connection");
  const triggers = t.files.filter((f) => blockKindOf(f.path) === "trigger");
  const programs = programSteps(t.files);
  return (
    <div className="min-h-0 flex-1 overflow-auto px-4 py-3 text-xs">
      <div className="mb-3">
        <label htmlFor="template-name" className="mb-1 flex items-baseline gap-1.5 font-medium">
          Name <span className="font-bold text-destructive">*</span>
        </label>
        <div
          className={
            "flex min-h-7.5 items-center gap-1.5 rounded-md border bg-background px-2.25 py-1 " +
            (bad ? "border-destructive outline-2 outline-danger-soft" : "border-input focus-within:border-ring focus-within:outline-2 focus-within:outline-ring/25")
          }
        >
          <input
            id="template-name"
            value={name}
            spellCheck={false}
            autoComplete="off"
            aria-invalid={bad || undefined}
            onChange={(e) => props.onName(e.target.value.trim())}
            onKeyDown={(e) => e.key === "Enter" && props.onEnter()}
            className="min-w-0 flex-1 border-0 bg-transparent p-0 font-mono text-xs outline-none"
          />
          {check?.state === "done" && conflicts.length === 0 && <span className="ml-auto text-2xs font-semibold text-success">✔ free</span>}
        </div>
        {check?.state === "invalid" ? (
          <div className="mt-0.75 text-2xs text-destructive">
            ✖ {name === "" ? "Enter a name." : "Use lower-case letters, digits and single dashes, starting with a letter, at most 40 characters."}
          </div>
        ) : check?.state === "error" ? (
          <div className="mt-0.75 text-2xs text-destructive">✖ {check.message}</div>
        ) : conflicts.length > 0 ? (
          <>
            <div className="mt-0.75 text-2xs text-destructive">✖ This name is taken in the project:</div>
            <ul className="m-0 mt-1 list-none p-0 text-2xs" data-testid="template-conflicts">
              {conflicts.map((c) => (
                <li key={c.path + c.message} className="flex gap-1.5 py-0.5">
                  <span className="font-bold text-destructive">!</span>
                  <span>{c.message}</span>
                </li>
              ))}
            </ul>
            <div className="mt-0.75 text-2xs text-muted-foreground">
              Choose another name, e.g.{" "}
              <button type="button" className="cursor-pointer border-0 bg-transparent p-0 font-mono text-2xs text-primary underline" onClick={() => props.onName(nextName(name))}>
                {nextName(name)}
              </button>
              .
            </div>
          </>
        ) : (
          <div className="mt-0.75 text-2xs text-muted-foreground">
            Replaces <span className="font-mono text-foreground">{"{name}"}</span> in file names and content
            {folder && (
              <>
                : folder <span className="font-mono text-foreground">{folder}/</span>
              </>
            )}
            . Lower-case letters, digits and dashes.
          </div>
        )}
      </div>
      {t.variables.length > 0 && (
        <Need icon={<ProjectIcon width={13} height={13} />} title="Variables" sum="project.yaml">
          {t.variables.map((v) => (
            <Item key={v.name} name={v.name} badge={<span className={badge(v.exists ? "plain" : "new")}>{v.exists ? "exists" : "new"}</span>}>
              {v.exists ? (
                "Keeps its value in project.yaml – shared with other files."
              ) : v.default ? (
                <>
                  Added with <span className="font-mono text-[10px]">{v.default}</span>
                </>
              ) : (
                "Added without a value; set it in project.yaml."
              )}
              {v.description && <> {v.description}</>}
            </Item>
          ))}
        </Need>
      )}
      {t.secrets.length > 0 && (
        <Need icon={<KeyIcon width={13} height={13} />} title="Secrets" sum="local store">
          {t.secrets.map((s) => {
            const envs = Object.entries(s.environments);
            const set = envs.length > 0 && envs.every(([, e]) => e.state === "set");
            return (
              <Item key={s.name} name={s.name} badge={<span className={badge(set ? "ok" : "warn")}>{set ? "✔ set" : "! not set"}</span>}>
                {set ? "Already set – used by other files too." : "Set it after creating; the Problems tab asks for it."}
                <span className="mt-0.5 flex flex-wrap gap-1">
                  {envs.map(([env, e]) => (
                    <span
                      key={env}
                      className={
                        "inline-flex h-4.5 items-center gap-0.75 rounded-full px-1.5 text-[10px] font-semibold " +
                        (e.state === "set" ? "bg-success-soft text-success" : "bg-warning-soft text-warning")
                      }
                    >
                      {e.state === "set" ? "✔" : "!"} {env || "project"}
                    </span>
                  ))}
                </span>
              </Item>
            );
          })}
        </Need>
      )}
      {connections.length > 0 && (
        <Need icon={<ConnectionIcon width={13} height={13} />} title="Connections" sum="always new">
          {connections.map((f) => (
            <Item key={f.path} name={nameOf(f.path)} badge={<span className={badge("new")}>new</span>}>
              A new <span className="font-mono text-[10px]">{field(f.content, "type") || "connection"}</span> connection. To use one you already have, change{" "}
              <span className="font-mono text-[10px]">connection:</span> of the steps afterwards and delete this one.
            </Item>
          ))}
        </Need>
      )}
      {triggers.length > 0 && (
        <Need icon={<TriggerIcon width={13} height={13} />} title="Triggers" sum="always off">
          {triggers.map((f) => (
            <Item key={f.path} name={nameOf(f.path)} badge={<span className={badge("plain")}>off</span>}>
              {field(f.content, "type") && (
                <>
                  Type <span className="font-mono text-[10px]">{field(f.content, "type")}</span>,{" "}
                </>
              )}
              created switched off; switch it on when it is set up.
            </Item>
          ))}
        </Need>
      )}
      {programs.length > 0 && (
        <Need icon={<TerminalIcon width={13} height={13} />} title="Runs programs">
          {[...new Set(programs.map((p) => p.type))].map((type) => {
            const steps = programs.filter((p) => p.type === type);
            return (
              <Item key={type} name={type} badge={<span className={badge("warn")}>! {steps.length === 1 ? "1 step" : `${steps.length} steps`}</span>}>
                {steps.map((s, i) => (
                  <span key={i}>
                    {i > 0 && ", "}
                    {s.step && (
                      <>
                        Step <span className="font-mono text-[10px]">{s.step}</span> in{" "}
                      </>
                    )}
                    <span className="font-mono text-[10px]">{fillName(s.file, name).split("/").pop()}</span>
                  </span>
                ))}
                . Nothing runs when you create the files.
              </Item>
            );
          })}
        </Need>
      )}
    </div>
  );
}

/** The folder all files of a template go to, with the name; empty if they do not share one. */
export function folderOf(t: TemplateDetail, name: string): string {
  const dirs = new Set(t.files.map((f) => (f.path.includes("/") ? fillName(f.path.slice(0, f.path.indexOf("/")), name) : "")));
  const [only] = dirs;
  return dirs.size === 1 && only ? only : "";
}

function Need(props: { icon: ReactNode; title: string; sum?: string; children: ReactNode }) {
  return (
    <section className="mt-1 border-t border-border pt-2.5">
      <h4 className="m-0 mb-1.5 flex items-center gap-1.5 text-xs font-semibold">
        <span className="inline-flex text-muted-foreground">{props.icon}</span>
        {props.title}
        {props.sum && <span className="ml-auto text-2xs font-normal text-muted-foreground">{props.sum}</span>}
      </h4>
      {props.children}
    </section>
  );
}

function Item(props: { name: string; badge: ReactNode; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[1fr_auto] gap-x-2 gap-y-px py-1.25 [&+&]:border-t [&+&]:border-dashed [&+&]:border-border" data-testid="template-need">
      <b className="truncate font-mono text-2xs font-semibold">{props.name}</b>
      {props.badge}
      <small className="col-span-2 text-2xs text-muted-foreground">{props.children}</small>
    </div>
  );
}
