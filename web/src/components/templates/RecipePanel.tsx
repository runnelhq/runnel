import { useMemo } from "react";
import { blockKindOf } from "../../files";
import { renderMarkdown } from "../../markdown";
import { fillName, type CreatedTemplate } from "../../templates";
import { CloseIcon, KindIcon } from "../Icons";

/**
 * The recipe beside the canvas after creating a template (E32c2, mockup
 * design/mockups/e32-templates.html, state created): the files it created with "Open", then
 * recipe.md with the name filled in. The recipe is not written into the project.
 */
export function RecipePanel(props: { created: CreatedTemplate; onOpen: (path: string) => void; onClose: () => void }) {
  const { template, name, result } = props.created;
  const text = fillName(template.recipe, name);
  const html = useMemo(() => renderMarkdown(text, { path: "recipe.md", files: new Set(), fileURL: () => "" }), [text]);
  return (
    <aside aria-label="Recipe" className="flex w-90 flex-none flex-col border-l border-border bg-background">
      <div className="flex h-9 flex-none items-center justify-between border-b border-border pr-2 pl-4">
        <span className="label-caps truncate">Recipe · {template.name}</span>
        <button
          type="button"
          title="Close"
          aria-label="Close the recipe"
          onClick={props.onClose}
          className="inline-grid size-6 cursor-pointer place-items-center rounded-sm border-0 bg-transparent text-muted-foreground hover:bg-muted"
        >
          <CloseIcon width={14} height={14} />
        </button>
      </div>
      <div className="min-h-0 flex-1 overflow-auto px-4.5 pt-3.5 pb-6 text-xs [overflow-wrap:anywhere]">
        <h2 className="m-0 mb-1 text-sm font-bold">What it created</h2>
        {result.files.map((f) => (
          <div key={f} className="mb-2 flex items-center gap-1.5 rounded-md border border-border bg-muted px-2.25 py-1.5 font-mono text-[11px]">
            <span className="inline-flex text-muted-foreground">
              <KindIcon kind={blockKindOf(f) ?? "other"} width={13} height={13} />
            </span>
            <span className="min-w-0 flex-1 truncate">
              {f}
              {blockKindOf(f) === "trigger" && " · off"}
            </span>
            <button type="button" onClick={() => props.onOpen(f)} className="cursor-pointer border-0 bg-transparent p-0 font-sans text-2xs text-primary hover:underline">
              Open
            </button>
          </div>
        ))}
        {result.variables.length > 0 && (
          <p className="m-0 mb-2 text-muted-foreground">
            Added to project.yaml: <span className="font-mono text-foreground">{result.variables.join(", ")}</span>
          </p>
        )}
        {text.trim() !== "" && <div className="runnel-md runnel-md-small mt-3" data-testid="recipe" dangerouslySetInnerHTML={{ __html: html }} />}
        <p className="m-0 mt-3 text-muted-foreground">
          Shown from recipe.md of the template, with the name filled in. It is not written into the project; New → From template… shows it again.
        </p>
      </div>
    </aside>
  );
}
