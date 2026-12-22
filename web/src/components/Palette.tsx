import { useEffect, useMemo, useRef, useState } from "react";
import { keyHint, matches } from "../shortcuts";
import { requestHelp } from "../help";
import { categoryLabel, compositeSource, groupLabel, isComposite, paletteDrag, paletteGroup, paletteMime, tileColor, transformCategoryLabel, useCatalog, type Descriptor } from "../catalog";
import { ActionIcon, ChevronIcon, SearchIcon } from "./Icons";

/** What the palette needs to know about the open file. */
export interface PaletteTarget {
  /** The file the target belongs to (E36: a target of the tab before is not used). */
  path: string;
  /** A pipeline lists the transforms, a workflow the actions. */
  kind: "workflow" | "pipeline";
  /** The active file is shown as an editable canvas. */
  editable: boolean;
  /** The workflow already has a start action (a second one is not allowed). */
  hasStart: boolean;
}

/**
 * Palette below the explorer (mockup E6b): the action types of the catalog by category
 * (types of plugins without a category by plugin),
 * with a search field ("/" jumps into it); for a pipeline the transform types (mockup
 * S25a). Entries are dragged onto the canvas.
 */
export function Palette(props: { target: PaletteTarget | null }) {
  const pipeline = props.target?.kind === "pipeline";
  const catalog = useCatalog(pipeline ? "pipeline" : "workflow");
  const labels = pipeline ? transformCategoryLabel : categoryLabel;
  const noun = pipeline ? "transform" : "action";
  const [query, setQuery] = useState("");
  const [closed, setClosed] = useState<Set<string>>(new Set());
  const search = useRef<HTMLInputElement>(null);

  // "/" jumps into the search field, unless the user is typing somewhere.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement | null;
      if (!matches(e, "focusSearch")) return;
      if (t && (t.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(t.tagName))) return;
      e.preventDefault();
      search.current?.focus();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const groups = useMemo(() => {
    // Every word of the search in type, name or description, e.g. "set field value" finds
    // core.calculate (the name of the transform in Apache Hop).
    const words = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
    const match = (d: Descriptor) => {
      if (d.internal) return false;
      const text = `${d.type} ${d.label} ${d.description}`.toLowerCase();
      return words.every((w) => text.includes(w));
    };
    const byCategory = new Map<string, Descriptor[]>();
    for (const d of [...catalog.values()].filter(match).sort((a, b) => a.label.localeCompare(b.label))) {
      const g = paletteGroup(d);
      byCategory.set(g, [...(byCategory.get(g) ?? []), d]);
    }
    // The categories in their order, then the groups of plugins by name.
    const order = Object.keys(labels);
    const rank = (g: string) => order.indexOf(g) + 1 || 99;
    return [...byCategory.entries()].sort(([a], [b]) => rank(a) - rank(b) || a.localeCompare(b));
  }, [catalog, query, labels]);

  const editable = props.target?.editable ?? false;

  return (
    <section aria-label="Palette" className="flex min-h-40 flex-1 flex-col border-t border-sidebar-border pt-0">
      <div className="flex h-9 shrink-0 items-center pl-4">
        <span className="label-caps">Palette</span>
      </div>
      <label className="mx-3 mb-2 flex h-7 shrink-0 items-center gap-1.5 rounded-md border border-input bg-background px-2 text-muted-foreground">
        <SearchIcon width={14} height={14} />
        <input
          ref={search}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Escape") {
              setQuery("");
              e.currentTarget.blur();
            }
          }}
          placeholder={`Search ${noun}s`}
          aria-label={`Search ${noun}s`}
          className="min-w-0 flex-1 border-0 bg-transparent text-foreground outline-none"
        />
        <kbd className="rounded-[3px] border border-border px-1 font-mono text-[10px]">/</kbd>
      </label>
      <div className="min-h-0 flex-1 overflow-auto pb-2">
        {groups.map(([category, items]) => {
          const open = query.trim() !== "" || !closed.has(category);
          return (
            <div key={category} role="group" aria-label={groupLabel(category, labels)}>
              <button
                type="button"
                aria-expanded={open}
                onClick={() =>
                  setClosed((c) => {
                    const next = new Set(c);
                    if (next.has(category)) next.delete(category);
                    else next.add(category);
                    return next;
                  })
                }
                className="flex h-6.5 w-full cursor-pointer items-center gap-1.5 border-0 bg-transparent px-4 text-xs font-semibold text-sidebar-foreground"
              >
                <ChevronIcon open={open} width={12} height={12} className="text-muted-foreground" />
                {groupLabel(category, labels)}
                <span className="ml-auto text-2xs font-normal text-muted-foreground">{items.length}</span>
              </button>
              {open && (
                <ul className="m-0 list-none px-2 py-0">
                  {items.map((d) => (
                    <Item
                      key={d.type}
                      d={d}
                      editable={editable}
                      blocked={!pipeline && d.type === "core.start" && !!props.target?.hasStart}
                      onHelp={() => requestHelp(d.type, pipeline ? "pipeline" : "workflow")}
                    />
                  ))}
                </ul>
              )}
            </div>
          );
        })}
        {groups.length === 0 && catalog.size > 0 && (
          <p className="mx-4 my-2 text-xs text-muted-foreground">
            No {noun} matches “{query}”.
          </p>
        )}
        <p className="mx-4 my-2 text-xs text-muted-foreground">
          {editable ? `Drag ${pipeline ? "a transform" : "an action"} onto the canvas, or onto a link to insert it between two steps.` : "Open a workflow or pipeline on the canvas to add steps."}
        </p>
      </div>
    </section>
  );
}

function Item(props: { d: Descriptor; editable: boolean; blocked: boolean; onHelp: () => void }) {
  const { d, editable, blocked } = props;
  const enabled = editable && !blocked;
  return (
    <li
      draggable={enabled}
      aria-disabled={!enabled}
      data-testid={`palette-${d.type}`}
      title={blocked ? "The workflow already has a start action" : `${d.label} – ${d.description}\nDrag to the canvas · ? or F1 for help`}
      // F1 on the tile in focus (its "?") opens the help (mockup E15c); the file view leaves it alone.
      onKeyDown={(e) => {
        if (e.key === "F1") {
          e.preventDefault();
          props.onHelp();
        }
      }}
      onDragStart={(e) => {
        e.dataTransfer.setData(paletteMime, d.type);
        e.dataTransfer.effectAllowed = "copy";
        paletteDrag.type = d.type;
      }}
      onDragEnd={() => {
        paletteDrag.type = null;
      }}
      className={
        "group flex h-8.5 items-center gap-2 rounded-md pr-1.5 pl-2 " +
        (enabled ? "cursor-grab hover:bg-sidebar-accent" : editable ? "cursor-not-allowed opacity-45" : "cursor-default opacity-70")
      }
    >
      <span
        className="grid size-5.5 shrink-0 place-items-center rounded-sm"
        style={{ background: tileColor(d), color: "var(--rn-tiefe-0)" }}
      >
        <ActionIcon type={d.type} known width={13} height={13} />
      </span>
      <span className="min-w-0 leading-tight">
        <span className="block truncate">{d.label}</span>
        <small className="block truncate font-mono text-[10px] text-muted-foreground">{d.type}</small>
      </span>
      {isComposite(d.type) && <SourceChip d={d} className="ml-auto" />}
      {/* "?" on the tile under the mouse or in focus (mockup E15c), like the buttons of the explorer. */}
      <button
        type="button"
        draggable={false}
        aria-label={`Help for ${d.type}`}
        title={`Help (${keyHint("help")})`}
        onClick={props.onHelp}
        className={(isComposite(d.type) ? "" : "ml-auto ") + "grid size-5.5 shrink-0 cursor-pointer place-items-center rounded-md border border-transparent bg-transparent text-xs leading-none font-semibold text-muted-foreground opacity-0 group-hover:opacity-100 hover:border-border hover:bg-accent hover:text-accent-foreground focus-visible:text-foreground focus-visible:opacity-100 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring"}
      >
        ?
      </button>
    </li>
  );
}

/** Where a composite action comes from (mockup E44a): "Project" or the name of its plugin. */
export function SourceChip(props: { d: Descriptor; className?: string }) {
  const source = compositeSource(props.d);
  return (
    <span
      title={`Composite action from ${props.d.plugin ? `plugin ${source}` : "the project"}`}
      className={
        "inline-flex h-4 shrink-0 items-center rounded-sm border border-border bg-background px-1.25 font-sans text-[10px] font-semibold whitespace-nowrap text-muted-foreground " +
        (props.className ?? "")
      }
    >
      {source}
    </span>
  );
}
