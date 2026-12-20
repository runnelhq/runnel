import type { ReactNode } from "react";
import type { TemplateDetail, TemplateList, TemplateSummary } from "../../templates";
import { CloudOffIcon, OffIcon, SearchIcon, TemplateIcon } from "../Icons";
import { folderOf, type NameCheck } from "./TemplateSetup";
import { TemplateTile } from "./TemplateTile";
import { countOf, day, filters, plural, type Filter } from "./list";

const base = "inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border px-2.5 text-xs font-medium disabled:cursor-default disabled:opacity-50";
export const btn = base + " border-input bg-background hover:bg-muted";
export const primaryBtn = base + " border-primary bg-primary text-primary-foreground";

/** Placeholders while the catalog loads. */
export function ListLoading() {
  return (
    <div className="flex-1 overflow-hidden" data-testid="templates-loading">
      {[0, 1, 2, 3].map((i) => (
        <div key={i}>
          <div className="mx-2 my-1 h-11 rounded-md bg-muted" />
          <div className="mx-2 my-1 h-11 w-[70%] rounded-md bg-muted" />
        </div>
      ))}
    </div>
  );
}

/** Search, kinds with their counts and the templates found; the chosen one is selected. */
export function TemplateListPane(props: {
  templates: TemplateSummary[];
  shown: TemplateSummary[];
  query: string;
  onQuery: (q: string) => void;
  filter: Filter;
  onFilter: (f: Filter) => void;
  chosen?: string;
  onChoose: (id: string) => void;
}) {
  const { templates, shown, query, filter } = props;
  return (
    <>
      <div className="flex-none px-3 pt-2.5 pb-2">
        <label className="flex h-7 items-center gap-1.5 rounded-md border border-input bg-background px-2 text-muted-foreground focus-within:border-ring">
          <SearchIcon width={13} height={13} />
          <input
            value={query}
            autoFocus
            onChange={(e) => props.onQuery(e.target.value)}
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
            onClick={() => props.onFilter(f.key)}
            className={
              "inline-flex h-5.5 cursor-pointer items-center gap-1 rounded-full border px-2 text-2xs " +
              (filter === f.key ? "border-primary bg-primary text-primary-foreground" : "border-border bg-transparent text-muted-foreground hover:text-foreground")
            }
          >
            {f.label} <span className="opacity-75">{countOf(templates, f.key)}</span>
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
            aria-selected={props.chosen === t.id}
            onClick={() => props.chosen !== t.id && props.onChoose(t.id)}
            className={
              "grid w-full cursor-pointer grid-cols-[28px_1fr] gap-x-2.5 gap-y-0.5 rounded-md border-0 px-2 py-1.75 text-left " +
              (props.chosen === t.id ? "bg-accent text-accent-foreground" : "bg-transparent text-foreground hover:bg-muted")
            }
          >
            <TemplateTile kind={t.kind} />
            <b className="truncate text-xs font-semibold">{t.name}</b>
            <span className={"line-clamp-2 text-2xs " + (props.chosen === t.id ? "opacity-85" : "text-muted-foreground")}>{t.description}</span>
          </button>
        ))}
      </div>
    </>
  );
}

/** The catalog could not be checked: the templates stored before, with "Try again". */
export function OfflineBanner(props: { list: TemplateList; onRetry: () => void }) {
  const { list } = props;
  return (
    <div className="flex flex-none items-start gap-2 border-b border-border bg-warning-soft px-4.5 py-2 text-2xs" role="status">
      <span className="font-bold text-warning">!</span>
      <span>
        <b>The catalog cannot be reached.</b> These are the templates stored{list.checked ? ` on ${day(list.checked)}` : " before"}, checked against their SHA-256 – they work
        as before.
      </span>
      <span className="flex-1" />
      <button type="button" className="-mt-0.5 inline-flex h-6 cursor-pointer items-center rounded-md border border-input bg-background px-2 text-2xs font-medium" onClick={props.onRetry}>
        Try again
      </button>
    </div>
  );
}

/** What "Create" does: the files, where and the variables added to project.yaml, or that nothing can be created. */
export function CreateSummary(props: { template: TemplateDetail; name: string; check: NameCheck | null }) {
  const { template, name, check } = props;
  const result = check?.state === "done" ? check.result : null;
  const folder = folderOf(template, name);
  const files = result?.files.length ?? template.files.length;
  const vars = result?.variables.length ?? 0;
  const conflict = (result?.conflicts ?? []).length > 0 || check?.state === "invalid";
  return (
    <small className="text-2xs text-muted-foreground" data-testid="template-summary">
      {conflict ? (
        "Nothing can be created with this name."
      ) : (
        <>
          Creates {plural(files, "file")}
          {folder ? (
            <>
              {" "}
              in <span className="font-mono">{folder}/</span>
            </>
          ) : (
            " in the project"
          )}
          {vars > 0 && ` and adds ${plural(vars, "variable")} to project.yaml`}. Nothing is overwritten and nothing runs.
        </>
      )}
    </small>
  );
}

/** The middle while the catalog loads, when it is turned off or cannot be reached. */
export function CatalogState(props: { list: TemplateList | null; failed: boolean; onRetry: () => void }) {
  if (!props.list && !props.failed) {
    return (
      <Empty icon={<TemplateIcon width={20} height={20} />} title="Loading the catalog…">
        Runnel asks the catalog for templates at most once a day; this can take up to 10 seconds.
      </Empty>
    );
  }
  if (props.list?.off) {
    return (
      <Empty icon={<OffIcon width={20} height={20} />} title="The template catalog is turned off">
        This server was started with <span className="font-mono">--templates-url off</span> (or RUNNEL_TEMPLATES_URL=off). Ask whoever runs it, or create workflows and pipelines
        with New.
      </Empty>
    );
  }
  return (
    <Empty icon={<CloudOffIcon width={20} height={20} />} title="The template catalog cannot be reached" onRetry={props.onRetry}>
      Runnel could not load the templates and has none stored from an earlier visit. Check the connection to the internet or a proxy (HTTPS_PROXY); details are in the
      server log.
    </Empty>
  );
}

/** A state of a pane: icon, title, text and "Try again". */
export function Empty(props: { icon: ReactNode; title: string; children?: ReactNode; onRetry?: () => void }) {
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
