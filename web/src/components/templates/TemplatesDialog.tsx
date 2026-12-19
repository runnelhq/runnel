import { useEffect, useRef, useState } from "react";
import { createTemplate, fetchTemplate, fetchTemplates, proposedName, validTemplateName, type TemplateDetail, type TemplateKind, type TemplateList, type CreatedTemplate } from "../../templates";
import { CloudOffIcon, OffIcon, SearchIcon, TemplateIcon } from "../Icons";
import { TemplatePreview } from "./TemplatePreview";
import { TemplateSetup, folderOf, type NameCheck } from "./TemplateSetup";
import { TemplateTile } from "./TemplateTile";

type Filter = "all" | TemplateKind;
const filters: { key: Filter; label: string }[] = [
  { key: "all", label: "All" },
  { key: "solution", label: "Solutions" },
  { key: "workflow", label: "Workflows" },
  { key: "pipeline", label: "Pipelines" },
];

/** A template being loaded, loaded, or why it cannot be. */
type Loaded = { id: string; template?: TemplateDetail; error?: string };

const day = (iso?: string) => (iso ? new Date(iso).toLocaleDateString("en-GB", { day: "numeric", month: "short", year: "numeric" }) : "");

/**
 * The dialog "New from template" (E32c1, mockup design/mockups/e32-templates.html): the
 * templates of the catalog on the left, the preview of the chosen one in the middle and
 * its name with what it needs on the right. The server checks the name (dryRun) while it
 * is typed and creates the files – all or nothing, overwriting nothing, running nothing.
 */
export function TemplatesDialog(props: {
  onCancel: () => void;
  onCreated: (created: CreatedTemplate) => void;
  /** Whether a path exists in the project ("new folder" in the preview). */
  exists: (path: string) => boolean;
}) {
  const [list, setList] = useState<TemplateList | null>(null);
  const [listError, setListError] = useState(false);
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<Filter>("all");
  const [loaded, setLoaded] = useState<Loaded | null>(null);
  const [name, setName] = useState("");
  const [check, setCheck] = useState<NameCheck | null>(null);
  const [creating, setCreating] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const cancel = useRef(props.onCancel);
  cancel.current = props.onCancel;

  const load = (again: boolean) => {
    setList(null);
    setListError(false);
    fetchTemplates(again).then(
      (l) => {
        setList(l);
        if (l.templates.length > 0) choose(l.templates[0].id);
      },
      () => setListError(true),
    );
  };
  useEffect(() => {
    load(false);
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && !e.defaultPrevented && cancel.current();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const choose = (id: string) => {
    setLoaded({ id });
    setName(proposedName({ id }));
    setCheck(null);
    fetchTemplate(id).then(
      (template) => setLoaded((cur) => (cur?.id === id ? { id, template } : cur)),
      (err: unknown) => setLoaded((cur) => (cur?.id === id ? { id, error: err instanceof Error ? err.message : String(err) } : cur)),
    );
  };

  // The server checks the name while it is typed (dryRun): files and names taken.
  const template = loaded?.template;
  useEffect(() => {
    if (!template) return;
    if (!validTemplateName(name)) return setCheck({ state: "invalid" });
    setCheck({ state: "checking" });
    let current = true;
    const timer = setTimeout(() => {
      createTemplate(template.id, name, true).then(
        (result) => current && setCheck({ state: "done", result }),
        (err: unknown) => current && setCheck({ state: "error", message: err instanceof Error ? err.message : String(err) }),
      );
    }, 250);
    return () => {
      current = false;
      clearTimeout(timer);
    };
  }, [template, name]);

  const create = async () => {
    if (!template) return;
    setCreating(true);
    try {
      const result = await createTemplate(template.id, name, false);
      if (result.created) return props.onCreated({ template, name, result });
      setCheck({ state: "done", result });
    } catch (err) {
      setCheck({ state: "error", message: err instanceof Error ? err.message : String(err) });
    } finally {
      setCreating(false);
    }
  };

  const templates = list?.templates ?? [];
  const q = query.trim().toLowerCase();
  const shown = templates.filter((t) => (filter === "all" || t.kind === filter) && (q === "" || `${t.name} ${t.description} ${t.id}`.toLowerCase().includes(q)));
  const empty = listError || list?.off || (list && templates.length === 0);
  const result = check?.state === "done" ? check.result : null;
  const ready = !!template && !!result && (result.conflicts ?? []).length === 0 && !creating;

  let left, middle, right;
  if (!list && !listError) {
    left = (
      <div className="flex-1 overflow-hidden" data-testid="templates-loading">
        {[0, 1, 2, 3].map((i) => (
          <div key={i}>
            <div className="mx-2 my-1 h-11 rounded-md bg-muted" />
            <div className="mx-2 my-1 h-11 w-[70%] rounded-md bg-muted" />
          </div>
        ))}
      </div>
    );
    middle = (
      <Empty icon={<TemplateIcon width={20} height={20} />} title="Loading the catalog…">
        Runnel asks the catalog for templates at most once a day; this can take up to 10 seconds.
      </Empty>
    );
  } else if (empty) {
    left = <div className="grid flex-1 place-items-center text-2xs text-muted-foreground">No templates</div>;
    middle = list?.off ? (
      <Empty icon={<OffIcon width={20} height={20} />} title="The template catalog is turned off">
        This server was started with <span className="font-mono">--templates-url off</span> (or RUNNEL_TEMPLATES_URL=off). Ask whoever runs it, or create workflows and pipelines
        with New.
      </Empty>
    ) : (
      <Empty icon={<CloudOffIcon width={20} height={20} />} title="The template catalog cannot be reached" onRetry={() => load(true)}>
        Runnel could not load the templates and has none stored from an earlier visit. Check the connection to the internet or a proxy (HTTPS_PROXY); details are in the
        server log.
      </Empty>
    );
  } else {
    left = (
      <>
        <div className="flex-none px-3 pt-2.5 pb-2">
          <label className="flex h-7 items-center gap-1.5 rounded-md border border-input bg-background px-2 text-muted-foreground focus-within:border-ring">
            <SearchIcon width={13} height={13} />
            <input
              value={query}
              autoFocus
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Search templates"
              aria-label="Search templates"
              className="min-w-0 flex-1 border-0 bg-transparent p-0 text-xs text-foreground outline-none"
            />
          </label>
        </div>
        <div className="flex flex-none flex-wrap gap-1 px-3 pb-2" role="group" aria-label="Kind">
          {filters.map((f) => (
            <button
              key={f.key}
              type="button"
              aria-pressed={filter === f.key}
              onClick={() => setFilter(f.key)}
              className={
                "inline-flex h-5.5 cursor-pointer items-center gap-1 rounded-full border px-2 text-2xs " +
                (filter === f.key ? "border-primary bg-primary text-primary-foreground" : "border-border bg-transparent text-muted-foreground hover:text-foreground")
              }
            >
              {f.label} <span className="opacity-75">{f.key === "all" ? templates.length : templates.filter((t) => t.kind === f.key).length}</span>
            </button>
          ))}
        </div>
        <div className="flex-1 overflow-auto px-2 pb-2" role="listbox" aria-label="Templates">
          {shown.length === 0 && <p className="m-0 px-2 py-3 text-2xs text-muted-foreground">No template matches.</p>}
          {shown.map((t) => (
            <button
              key={t.id}
              type="button"
              role="option"
              aria-selected={loaded?.id === t.id}
              onClick={() => loaded?.id !== t.id && choose(t.id)}
              className={
                "grid w-full cursor-pointer grid-cols-[28px_1fr] gap-x-2.5 gap-y-0.5 rounded-md border-0 px-2 py-1.75 text-left " +
                (loaded?.id === t.id ? "bg-accent text-accent-foreground" : "bg-transparent text-foreground hover:bg-muted")
              }
            >
              <TemplateTile kind={t.kind} />
              <b className="truncate text-xs font-semibold">{t.name}</b>
              <span className={"line-clamp-2 text-2xs " + (loaded?.id === t.id ? "opacity-85" : "text-muted-foreground")}>{t.description}</span>
            </button>
          ))}
        </div>
      </>
    );
    if (loaded?.error) {
      middle = (
        <Empty icon={<CloudOffIcon width={20} height={20} />} title="This template cannot be loaded">
          {loaded.error}
        </Empty>
      );
    } else if (template) {
      // An invalid name is not filled in: the preview shows {name}.
      middle = <TemplatePreview key={template.id} template={template} name={validTemplateName(name) ? name : "{name}"} check={result} exists={props.exists} />;
      right = <TemplateSetup template={template} name={name} onName={setName} check={check} />;
    } else if (loaded) {
      middle = <Empty icon={<TemplateIcon width={20} height={20} />} title="Loading the template…" />;
    }
  }

  const folder = template ? folderOf(template, name) : "";
  const files = result?.files.length ?? template?.files.length ?? 0;
  const vars = result?.variables.length ?? 0;
  const conflict = (result?.conflicts ?? []).length > 0 || check?.state === "invalid";
  return (
    <div className="fixed inset-0 z-50 grid place-items-center bg-tiefe-950/40" onMouseDown={(e) => e.target === e.currentTarget && props.onCancel()}>
      <div
        ref={ref}
        role="dialog"
        aria-modal="true"
        aria-label="New from template"
        className="flex h-170 max-h-[calc(100vh-32px)] w-280 max-w-[calc(100vw-32px)] flex-col rounded-xl border border-border bg-card text-xs text-card-foreground shadow-lg"
      >
        <div className="flex flex-none items-center gap-2.5 border-b border-border px-4.5 pt-3.5 pb-3">
          <TemplateIcon width={18} height={18} />
          <h2 className="m-0 text-md font-semibold">New from template</h2>
          {list?.offline && <span className="ml-auto inline-flex h-5 items-center rounded-full bg-warning-soft px-2 text-2xs font-semibold text-warning">! offline</span>}
        </div>
        {list?.offline && (
          <div className="flex flex-none items-start gap-2 border-b border-border bg-warning-soft px-4.5 py-2 text-2xs" role="status">
            <span className="font-bold text-warning">!</span>
            <span>
              <b>The catalog cannot be reached.</b> These are the templates stored{list.checked ? ` on ${day(list.checked)}` : " before"}, checked against their SHA-256 – they work
              as before.
            </span>
            <span className="flex-1" />
            <button type="button" className="-mt-0.5 inline-flex h-6 cursor-pointer items-center rounded-md border border-input bg-background px-2 text-2xs font-medium" onClick={() => load(true)}>
              Try again
            </button>
          </div>
        )}
        <div className={"grid min-h-0 flex-1 " + (right ? "grid-cols-[280px_1fr_300px]" : "grid-cols-[280px_1fr]")}>
          <div className="flex min-h-0 min-w-0 flex-col">{left}</div>
          <div className="flex min-h-0 min-w-0 flex-col border-l border-border">{middle}</div>
          {right && <div className="flex min-h-0 min-w-0 flex-col border-l border-border">{right}</div>}
        </div>
        <div className="flex flex-none items-center gap-2 border-t border-border px-4.5 py-3">
          {template && (
            <small className="text-2xs text-muted-foreground" data-testid="template-summary">
              {conflict ? (
                "Nothing can be created with this name."
              ) : (
                <>
                  Creates {files === 1 ? "1 file" : `${files} files`}
                  {folder ? (
                    <>
                      {" "}
                      in <span className="font-mono">{folder}/</span>
                    </>
                  ) : (
                    " in the project"
                  )}
                  {vars > 0 && ` and adds ${vars === 1 ? "1 variable" : `${vars} variables`} to project.yaml`}. Nothing is overwritten and nothing runs.
                </>
              )}
            </small>
          )}
          <span className="flex-1" />
          <button type="button" className={btn} onClick={props.onCancel}>
            Cancel
          </button>
          <button type="button" className={base + " border-primary bg-primary text-primary-foreground"} disabled={!ready} onClick={() => void create()}>
            Create
          </button>
        </div>
      </div>
    </div>
  );
}

const base = "inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border px-2.5 text-xs font-medium disabled:cursor-default disabled:opacity-50";
const btn = base + " border-input bg-background hover:bg-muted";

function Empty(props: { icon: React.ReactNode; title: string; children?: React.ReactNode; onRetry?: () => void }) {
  return (
    <div className="grid flex-1 place-items-center p-6 text-center text-muted-foreground" role="status">
      <div className="max-w-105">
        <span className="inline-grid size-10 place-items-center rounded-full bg-muted">{props.icon}</span>
        <h3 className="mx-0 mt-2 mb-1 text-sm text-foreground">{props.title}</h3>
        {props.children && <p className="m-0 mb-3 text-xs">{props.children}</p>}
        {props.onRetry && (
          <button type="button" className={btn} onClick={props.onRetry}>
            Try again
          </button>
        )}
      </div>
    </div>
  );
}
