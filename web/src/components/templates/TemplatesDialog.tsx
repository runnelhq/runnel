import { useEffect, useRef, useState } from "react";
import { useLoad } from "../../load";
import { createTemplate, fetchTemplate, fetchTemplates, proposedName, validTemplateName, type CreatedTemplate } from "../../templates";
import { TemplateIcon } from "../Icons";
import { TemplatePreview } from "./TemplatePreview";
import { TemplateSetup, type NameCheck } from "./TemplateSetup";
import { CatalogState, CreateSummary, ListLoading, OfflineBanner, State, TemplateListPane } from "./TemplateParts";
import { shownTemplates, type Filter } from "./list";
import { Modal } from "../Modal";
import { Button } from "../ui/Button";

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
  // Try again asks the catalog again.
  const [attempt, setAttempt] = useState(0);
  const { data: list, error: listError } = useLoad(`${attempt}`, () => fetchTemplates(attempt > 0));
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<Filter>("all");
  // The template chosen, else the first one, and the name typed for it, else the proposed one.
  const [picked, setPicked] = useState<string | null>(null);
  const chosen = picked ?? list?.templates[0]?.id ?? null;
  const [typed, setName] = useState<string | null>(null);
  const name = typed ?? (chosen ? proposedName({ id: chosen }) : "");
  const [check, setCheck] = useState<NameCheck | null>(null);
  const [creating, setCreating] = useState(false);
  const ref = useRef<HTMLDivElement>(null);

  const choose = (id: string | null) => {
    setPicked(id);
    setName(null);
    if (id !== chosen) setCheck(null);
  };
  const retry = () => {
    choose(null);
    setAttempt((n) => n + 1);
  };
  const { data: template, error: templateError } = useLoad(chosen, () => fetchTemplate(chosen!));

  // The server checks the name while it is typed (dryRun): files and names taken.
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
    middle = <CatalogState list={list} failed={!!listError} onRetry={retry} />;
  } else {
    left = (
      <TemplateListPane
        templates={templates}
        shown={shown}
        query={query}
        onQuery={setQuery}
        filter={filter}
        onFilter={setFilter}
        chosen={chosen ?? undefined}
        onChoose={choose}
      />
    );
    if (templateError) {
      middle = (
        <State title="This template cannot be loaded">
          {templateError.message}
        </State>
      );
    } else if (template) {
      // An invalid name is not filled in: the preview shows {name}.
      middle = <TemplatePreview key={template.id} template={template} name={validTemplateName(name) ? name : "{name}"} check={result} exists={props.exists} />;
      right = <TemplateSetup template={template} name={name} onName={setName} check={check} onEnter={() => ready && void create()} />;
    } else if (chosen) {
      middle = <State title="Loading the template…" />;
    }
  }

  return (
    <Modal
      boxRef={ref}
      label="New from template"
      onCancel={props.onCancel}
      className="flex h-170 max-h-[calc(100vh-32px)] w-280 max-w-[calc(100vw-32px)] flex-col bg-card text-xs text-card-foreground"
    >
      <div className="flex flex-none items-center gap-2.5 border-b border-border px-4.5 pt-3.5 pb-3">
        <TemplateIcon width={18} height={18} />
        <h2 className="m-0 text-md font-semibold">New from template</h2>
        {list?.offline && <span className="ml-auto inline-flex h-5 items-center rounded-full bg-warning-soft px-2 text-2xs font-semibold text-warning">! offline</span>}
      </div>
      {list?.offline && <OfflineBanner list={list} onRetry={retry} />}
      <div className={"grid min-h-0 flex-1 " + (right ? "grid-cols-[280px_1fr_300px]" : "grid-cols-[280px_1fr]")}>
        <div className="flex min-h-0 min-w-0 flex-col">{left}</div>
        <div className="flex min-h-0 min-w-0 flex-col border-l border-border">{middle}</div>
        {right && <div className="flex min-h-0 min-w-0 flex-col border-l border-border">{right}</div>}
      </div>
      <div className="flex flex-none items-center gap-2 border-t border-border px-4.5 py-3">
        {template && <CreateSummary template={template} name={name} check={check} />}
        <span className="flex-1" />
        <Button onClick={props.onCancel}>Cancel</Button>
        <Button kind="primary" disabled={!ready} onClick={() => void create()}>
          Create
        </Button>
      </div>
    </Modal>
  );
}
