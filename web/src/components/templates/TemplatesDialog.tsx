import { useEffect, useRef, useState } from "react";
import { createTemplate, fetchTemplate, fetchTemplates, proposedName, validTemplateName, type TemplateDetail, type TemplateList, type CreatedTemplate } from "../../templates";
import { CloudOffIcon, TemplateIcon } from "../Icons";
import { TemplatePreview } from "./TemplatePreview";
import { TemplateSetup, type NameCheck } from "./TemplateSetup";
import { btn, CatalogState, CreateSummary, Empty, ListLoading, OfflineBanner, primaryBtn, TemplateListPane } from "./TemplateParts";
import { shownTemplates, type Filter } from "./list";
import { useReturnFocus } from "../returnFocus";

/** A template being loaded, loaded, or why it cannot be. */
type Loaded = { id: string; template?: TemplateDetail; error?: string };

/**
 * The dialog "New from template" (E32c1, mockup design/mockups/e32-templates.html): the
 * templates of the catalog on the left, the preview of the chosen one in the middle and
 * its name with what it needs on the right. The server checks the name (dryRun) while it
 * is typed and creates the files – all or nothing, overwriting nothing, running nothing.
 */
export function TemplatesDialog(props: {
  onCancel: () => void;
  onCreated: (created: CreatedTemplate) => void;
  /** Whether project.yaml has unsaved changes: a template with variables writes them there. */
  projectUnsaved: () => boolean;
  /** Whether a path exists in the project ("new folder" in the preview). */
  exists: (path: string) => boolean;
}) {
  useReturnFocus();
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
    if (result && result.variables.length > 0 && props.projectUnsaved()) {
      return setCheck({ state: "error", message: "Save or close project.yaml first: it has unsaved changes" });
    }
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
  const shown = shownTemplates(templates, filter, query);
  const empty = listError || list?.off || (list && templates.length === 0);
  const result = check?.state === "done" ? check.result : null;
  const ready = !!template && !!result && (result.conflicts ?? []).length === 0 && !creating;

  let left, middle, right;
  if (empty || !list) {
    left = list || listError ? <div className="grid flex-1 place-items-center text-2xs text-muted-foreground">No templates</div> : <ListLoading />;
    middle = <CatalogState list={list} failed={listError} onRetry={() => load(true)} />;
  } else {
    left = (
      <TemplateListPane
        templates={templates}
        shown={shown}
        query={query}
        onQuery={setQuery}
        filter={filter}
        onFilter={setFilter}
        chosen={loaded?.id}
        onChoose={choose}
      />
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
      right = <TemplateSetup template={template} name={name} onName={setName} check={check} onEnter={() => ready && void create()} />;
    } else if (loaded) {
      middle = <Empty icon={<TemplateIcon width={20} height={20} />} title="Loading the template…" />;
    }
  }

  return (
    <div className="fixed inset-0 z-50 grid place-items-center bg-tiefe-950/45" onMouseDown={(e) => e.target === e.currentTarget && props.onCancel()}>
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
        {list?.offline && <OfflineBanner list={list} onRetry={() => load(true)} />}
        <div className={"grid min-h-0 flex-1 " + (right ? "grid-cols-[280px_1fr_300px]" : "grid-cols-[280px_1fr]")}>
          <div className="flex min-h-0 min-w-0 flex-col">{left}</div>
          <div className="flex min-h-0 min-w-0 flex-col border-l border-border">{middle}</div>
          {right && <div className="flex min-h-0 min-w-0 flex-col border-l border-border">{right}</div>}
        </div>
        <div className="flex flex-none items-center gap-2 border-t border-border px-4.5 py-3">
          {template && <CreateSummary template={template} name={name} check={check} />}
          <span className="flex-1" />
          <button type="button" className={btn} onClick={props.onCancel}>
            Cancel
          </button>
          <button type="button" className={primaryBtn} disabled={!ready} onClick={() => void create()}>
            Create
          </button>
        </div>
      </div>
    </div>
  );
}
