import { useEffect, useState, type ReactNode } from "react";
import { joinPath, keyPath, plural, typeOf, type Truncation } from "../../stepdata";
import { ChevronIcon, LockIcon } from "../Icons";
import { cutText } from "./data";

/**
 * A value as tree (tab "Data", E23); also the test data and the result of "Try it" (E25b), there
 * with the values the expression reads marked (used), ⚠ at data the run cut (cutSign) and
 * paths to insert into the expression (onInsert): a click on a value, or "Insert" in its row,
 * also for lists and objects, which a click opens.
 */
export function Tree(props: {
  value: unknown;
  cuts: Truncation[];
  selected: string | null;
  base: string;
  onSelect: (rel: string) => void;
  open: string[];
  label?: string;
  used?: Set<string>;
  cutSign?: boolean;
  onInsert?: (path: string) => void;
}) {
  const [open, setOpen] = useState(() => new Set(props.open));
  // Paths to open that come later (the values an expression reads) are opened as well.
  const opened = props.open.join("\n");
  useEffect(() => {
    if (opened) setOpen((o) => new Set([...o, ...opened.split("\n")]));
  }, [opened]);
  const [more, setMore] = useState<Record<string, number>>({});
  const cutAt = (rel: string) => props.cuts.find((c) => (c.path ?? "") === rel);
  const toggle = (rel: string) => setOpen((o) => new Set(o.has(rel) ? [...o].filter((x) => x !== rel) : [...o, rel]));
  const rows: ReactNode[] = [];
  const row = (key: string | number, v: unknown, rel: string, depth: number) => {
    const t = typeOf(v);
    const container = t === "list" || t === "object";
    const isOpen = open.has(rel);
    const cut = cutAt(rel);
    const full = joinPath(props.base, rel);
    const n = container ? Object.keys(v as object).length : 0;
    const used = props.used?.has(full);
    rows.push(
      <div
        key={rel}
        data-used={used || undefined}
        role="treeitem"
        aria-expanded={container ? isOpen : undefined}
        aria-selected={props.selected === full}
        title={full}
        // Keeps the cursor of the expression where it is.
        onMouseDown={props.onInsert && ((e) => e.preventDefault())}
        onClick={() => {
          props.onSelect(rel);
          if (container) toggle(rel);
          else props.onInsert?.(full);
        }}
        className="group relative grid min-h-6 cursor-pointer grid-cols-[minmax(150px,210px)_64px_1fr] items-center pr-2.5 pl-1 font-mono text-2xs whitespace-nowrap hover:bg-muted aria-selected:bg-accent aria-selected:text-accent-foreground"
      >
        {used && <span aria-hidden="true" className="absolute top-1 bottom-1 left-0 w-0.5 rounded-sm bg-expression" />}
        <span className={"flex items-center gap-0.5 overflow-hidden" + (used ? " text-expression" : "")}>
          <span className="shrink-0" style={{ width: depth * 14 }} />
          <span className="inline-grid w-3.5 shrink-0 place-items-center text-muted-foreground">{container && <ChevronIcon open={isOpen} width={11} height={11} />}</span>
          {typeof key === "number" ? <span className="text-muted-foreground">[{key}]</span> : key}
        </span>
        <span className="text-[10px] text-muted-foreground">{t}</span>
        <span className={"truncate " + (container || t === "null" ? "font-sans text-muted-foreground italic" : t === "string" ? "" : "text-expression")}>
          {cut && props.cutSign && <span className="mr-0.75 font-bold text-warning not-italic">⚠</span>}
          {v === "***" ? (
            <span className="inline-flex items-center gap-1.25" title="Secrets show as ***">
              <LockIcon width={12} height={12} className="text-muted-foreground" />
              ***
            </span>
          ) : t === "list"
            ? plural(cut ? cut.length : n, "entry", "entries") + (cut ? ` · first ${cut.kept.toLocaleString("en-US")} kept` : "")
            : t === "object"
              ? plural(cut ? cut.length : n, "key") + (cut ? ` · first ${cut.kept.toLocaleString("en-US")} kept` : "")
              : t === "string"
                ? `"${v as string}"` + (cut ? ` … (${cutText(cut)} kept)` : "")
                : String(v ?? "null")}
        </span>
        {props.onInsert && (
          <button
            type="button"
            title={`Insert ${full}`}
            onClick={(e) => {
              e.stopPropagation();
              props.onInsert?.(full);
            }}
            className="absolute right-1.5 h-5 cursor-pointer rounded-sm border border-input bg-background px-1.5 font-sans text-2xs text-foreground opacity-0 group-hover:opacity-100 hover:bg-muted focus-visible:opacity-100"
          >
            Insert
          </button>
        )}
      </div>,
    );
    if (container && isOpen) children(v, rel, depth + 1);
  };
  const children = (v: unknown, rel: string, depth: number) => {
    const list = Array.isArray(v) ? v.map((x, i) => [i, x] as const) : Object.entries(v as object);
    const limit = Array.isArray(v) ? (more[rel] ?? 100) : list.length;
    for (const [k, x] of list.slice(0, limit)) row(k, x, keyPath(rel, k), depth);
    if (list.length > limit) {
      const cut = cutAt(rel);
      rows.push(
        <div key={rel + "…"} className="grid min-h-6 grid-cols-[minmax(150px,210px)_64px_1fr] items-center pr-2.5 pl-1 text-2xs">
          <span className="font-mono text-muted-foreground" style={{ paddingLeft: depth * 14 + 16 }}>
            …
          </span>
          <span />
          <span className="text-muted-foreground italic">
            {cut ? `${(cut.kept - limit).toLocaleString("en-US")} more kept · ${(cut.length - cut.kept).toLocaleString("en-US")} not kept` : `${list.length - limit} more entries`}
            <button type="button" onClick={() => setMore((m) => ({ ...m, [rel]: limit + 100 }))} className="ml-1.5 cursor-pointer border-0 bg-transparent p-0 text-2xs text-primary not-italic underline underline-offset-2">
              Show more
            </button>
          </span>
        </div>,
      );
    }
  };
  if (props.value !== null && typeof props.value === "object") children(props.value, "", 0);
  else row("output", props.value, "", 0);
  return (
    <div role="tree" aria-label={props.label ?? "Output"}>
      {rows}
    </div>
  );
}
