import { useMemo, useState } from "react";
import { blockKindOf } from "../../files";
import { renderMarkdown } from "../../markdown";
import { fillName, programSteps, type TemplateDetail, type TemplateResult } from "../../templates";
import { BookIcon, FolderIcon, KindIcon } from "../Icons";
import { Named, TemplateCode, markName } from "./TemplateCode";
import { TemplateTile, kindLabel } from "./TemplateTile";

type Tab = "recipe" | "files" | "project";

const tabClass = (on: boolean) =>
  "inline-flex h-7.5 cursor-pointer items-center gap-1.5 rounded-t-sm border-0 bg-transparent px-2.5 text-xs " +
  (on ? "font-medium text-foreground shadow-[inset_0_-2px_0_var(--primary)]" : "text-muted-foreground hover:text-foreground");

const plural = (n: number, one: string) => `${n} ${one}${n === 1 ? "" : "s"}`;

/** Lines of a trigger that keep it off (enabled: false), marked in the preview. */
const offLines = (content: string) =>
  content.split(/\r?\n/).flatMap((l, i) => (/^enabled:\s*false\s*(#.*)?$/.test(l) ? [i + 1] : []));

/**
 * The preview of a template (mockup E32b, middle column): head with kind and what it
 * needs, the description and the tabs Recipe, Files and project.yaml, each as it will be
 * written with the chosen name.
 */
export function TemplatePreview(props: {
  template: TemplateDetail;
  name: string;
  /** The answer of the server's check (dryRun) for the name. */
  check: TemplateResult | null;
  /** Whether a folder exists in the project ("new folder" otherwise). */
  exists: (path: string) => boolean;
}) {
  const t = props.template;
  const programs = useMemo(() => programSteps(t.files), [t.files]);
  const [tab, setTab] = useState<Tab>("recipe");
  const added = t.variables.filter((v) => !v.exists).length;
  const meta = [plural(t.files.length, "file")];
  if (t.variables.length > 0) meta.push(plural(t.variables.length, "variable"));
  if (t.secrets.length > 0) meta.push(plural(t.secrets.length, "secret"));
  return (
    <>
      <div className="flex flex-none items-center gap-2.5 px-4 pt-3 pb-1.5">
        <TemplateTile kind={t.kind} />
        <h3 className="m-0 text-sm font-semibold">{t.name}</h3>
        <span className="inline-flex h-5 items-center rounded-full bg-secondary px-2 text-2xs font-semibold text-secondary-foreground">{kindLabel(t.kind)}</span>
        <span className="ml-auto text-2xs text-muted-foreground" data-testid="template-meta">
          {meta.join(" · ")}
        </span>
      </div>
      <p className="m-0 flex-none px-4 pb-2 text-xs text-muted-foreground">{t.description}</p>
      <div role="tablist" className="flex flex-none gap-0.5 border-b border-border px-3">
        <button type="button" role="tab" aria-selected={tab === "recipe"} className={tabClass(tab === "recipe")} onClick={() => setTab("recipe")}>
          Recipe
        </button>
        <button type="button" role="tab" aria-selected={tab === "files"} className={tabClass(tab === "files")} onClick={() => setTab("files")}>
          Files <span className="text-[10px] text-muted-foreground">{t.files.length}</span>
          {programs.length > 0 && <span className="font-bold text-warning" title="Runs a program">!</span>}
        </button>
        <button type="button" role="tab" aria-selected={tab === "project"} className={tabClass(tab === "project")} onClick={() => setTab("project")}>
          project.yaml <span className="text-[10px] text-muted-foreground">{added > 0 ? `+${added}` : "unchanged"}</span>
        </button>
      </div>
      {tab === "recipe" && <Recipe text={fillName(t.recipe, props.name)} />}
      {tab === "files" && <Files template={t} name={props.name} programs={programs} exists={props.exists} />}
      {tab === "project" && <ProjectYaml template={t} name={props.name} check={props.check} />}
    </>
  );
}

/** recipe.md with the name filled in, as a formatted document; links only to the web. */
function Recipe(props: { text: string }) {
  const html = useMemo(() => renderMarkdown(props.text, { path: "recipe.md", files: new Set(), fileURL: () => "" }), [props.text]);
  return (
    <div className="min-h-0 flex-1 overflow-auto px-4.5 pt-3.5 pb-6 text-xs [overflow-wrap:anywhere]" data-testid="template-recipe">
      {props.text.trim() === "" ? (
        <p className="text-muted-foreground">This template has no recipe.</p>
      ) : (
        <div className="runnel-md runnel-md-small" dangerouslySetInnerHTML={{ __html: html }} />
      )}
    </div>
  );
}

function Files(props: { template: TemplateDetail; name: string; programs: ReturnType<typeof programSteps>; exists: (path: string) => boolean }) {
  const { template: t, name, programs } = props;
  const [chosen, setChosen] = useState(t.main && t.files.some((f) => f.path === t.main) ? t.main : t.files[0]?.path);
  const file = t.files.find((f) => f.path === chosen) ?? t.files[0];
  // The files by folder, in the order of the template.
  const dirs = new Map<string, typeof t.files>();
  for (const f of t.files) {
    const dir = f.path.includes("/") ? f.path.slice(0, f.path.lastIndexOf("/")) : "";
    dirs.set(dir, [...(dirs.get(dir) ?? []), f]);
  }
  if (!file) return null;
  const filled = fillName(file.path, name);
  const lines = file.content.replace(/\n$/, "").split(/\r?\n/).length;
  const steps = programs.filter((p) => p.file === file.path);
  const trigger = blockKindOf(file.path) === "trigger";
  const marked = new Set([...steps.flatMap((s) => s.lines), ...(trigger ? offLines(file.content) : [])]);
  return (
    <div className="grid min-h-0 flex-1 grid-cols-[220px_1fr]">
      <div className="overflow-auto border-r border-border p-1.5" data-testid="template-files">
        {[...dirs].map(([dir, files]) => (
          <div key={dir}>
            {dir && (
              <div className="flex items-center gap-1.5 px-1.5 pt-1.5 pb-0.5 font-mono text-[11px] text-muted-foreground">
                <FolderIcon width={13} height={13} />
                <span>
                  <Named text={markName(dir, name)} />/
                </span>
                {!props.exists(fillName(dir, name)) && <span className="ml-auto font-sans text-[10px] font-semibold">new folder</span>}
              </div>
            )}
            {files.map((f) => {
              const base = f.path.slice(dir ? dir.length + 1 : 0);
              const runs = programs.some((p) => p.file === f.path);
              return (
                <button
                  key={f.path}
                  type="button"
                  aria-pressed={f === file}
                  onClick={() => setChosen(f.path)}
                  className={
                    "flex w-full cursor-pointer items-center gap-1.5 rounded-sm border-0 py-1.25 pr-1.5 text-left font-mono text-[11px] whitespace-nowrap " +
                    (dir ? "pl-5.5 " : "pl-1.5 ") +
                    (f === file ? "bg-accent text-accent-foreground" : "bg-transparent text-foreground hover:bg-muted")
                  }
                >
                  <span className="inline-flex text-muted-foreground">
                    <KindIcon kind={blockKindOf(f.path) ?? "other"} width={13} height={13} />
                  </span>
                  <span className="truncate">
                    <Named text={markName(base, name)} />
                  </span>
                  {blockKindOf(f.path) === "trigger" && <span className="ml-auto font-sans text-[10px] font-semibold text-muted-foreground">off</span>}
                  {runs && (
                    <span className="ml-auto font-sans font-bold text-warning" title="Runs a program">
                      !
                    </span>
                  )}
                </button>
              );
            })}
          </div>
        ))}
        {t.recipe.trim() !== "" && (
          <div className="flex items-center gap-1.5 px-1.5 py-1.25 font-mono text-[11px] text-muted-foreground">
            <BookIcon width={13} height={13} />
            recipe.md <span className="ml-1 font-sans text-[10px] font-semibold">not created</span>
          </div>
        )}
      </div>
      <div className="flex min-h-0 min-w-0 flex-col">
        <div className="flex h-7.5 flex-none items-center overflow-hidden border-b border-border px-3 font-mono text-[11px] whitespace-nowrap text-muted-foreground">
          {filled} · {plural(lines, "line")} · as it will be written
        </div>
        {trigger && (
          <Note tone="info">
            Triggers are always created <b>switched off</b> (<span className="font-mono">enabled: false</span>). Switch it on in the editor once it is set up.
          </Note>
        )}
        {steps.length > 0 && (
          <Note tone="warn">
            <b>Runs a program on this computer:</b> <span className="font-mono">{steps[0].type}</span> in line {steps[0].lines[0]} runs with the rights of the user who runs Runnel.
            Read the lines before you create it.
          </Note>
        )}
        <TemplateCode key={file.path} text={file.content} name={name} marked={marked} />
      </div>
    </div>
  );
}

/** project.yaml after creating: the added variables marked, or why it stays as it is. */
function ProjectYaml(props: { template: TemplateDetail; name: string; check: TemplateResult | null }) {
  const { check } = props;
  const added = props.template.variables.filter((v) => !v.exists);
  if (added.length === 0) {
    return (
      <Note tone="info">
        project.yaml stays as it is
        {props.template.variables.length > 0 ? ": it has the variables of this template already, and they keep their values." : ": the template needs no variables."}
      </Note>
    );
  }
  if (!check?.projectYaml) {
    return (
      <Note tone="info">
        Adds {added.map((v) => v.name).join(", ")} to the variables of project.yaml. Existing variables keep their values.
      </Note>
    );
  }
  const names = new Set(check.variables);
  const lines = new Set(
    check.projectYaml.split(/\r?\n/).flatMap((l, i) => {
      const m = /^\s+([A-Z][A-Z0-9_]*)\s*:/.exec(l);
      return m && names.has(m[1]) ? [i + 1] : [];
    }),
  );
  return (
    <>
      <Note tone="info">The new variables are added; existing ones keep their values. Change them later in project.yaml.</Note>
      <TemplateCode text={check.projectYaml} name={props.name} added={lines} />
    </>
  );
}

function Note(props: { tone: "info" | "warn"; children: React.ReactNode }) {
  return (
    <div
      className={
        "mx-3 my-2 flex flex-none gap-2 rounded-md px-2.25 py-1.75 text-2xs [&_b]:text-foreground " +
        (props.tone === "warn" ? "bg-warning-soft" : "bg-muted text-muted-foreground")
      }
    >
      <span className={"font-bold " + (props.tone === "warn" ? "text-warning" : "text-primary")}>{props.tone === "warn" ? "!" : "i"}</span>
      <span>{props.children}</span>
    </div>
  );
}
