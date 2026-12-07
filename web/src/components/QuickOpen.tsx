import { useEffect, useMemo, useRef, useState } from "react";
import { kindOf, tabName } from "../files";
import { count, fuzzyFiles } from "../search";
import { keyHint } from "../shortcuts";
import { KindIcon, SearchIcon } from "./Icons";

/** Shown entries at most; the field narrows them. */
const shownMax = 50;

const dirOf = (path: string) => (path.includes("/") ? path.slice(0, path.lastIndexOf("/")) : "");

/** Marks the letters at the positions hits in the ring colour (mockup E28). */
function Letters(props: { text: string; hits: number[] }) {
  if (props.hits.length === 0) return <>{props.text}</>;
  const set = new Set(props.hits);
  return (
    <>
      {[...props.text].map((c, i) =>
        set.has(i) ? (
          <span key={i} data-hit className="font-bold text-ring">
            {c}
          </span>
        ) : (
          c
        ),
      )}
    </>
  );
}

/**
 * Quick open (mockup E28, Ctrl+P): a field at the top centre of the editor over all files of the
 * project. Fuzzy search over name and path; with an empty field the recently opened files (per
 * browser and project), marked "open" for open tabs and ● for unsaved changes. ↑↓ choose, Enter
 * opens, Esc or a click outside closes.
 */
export function QuickOpen(props: {
  files: string[];
  recent: string[];
  tabs: string[];
  dirty: Set<string>;
  onOpen: (path: string) => void;
  onClose: () => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const close = useRef(props.onClose);
  close.current = props.onClose;
  useEffect(() => {
    const onDown = (e: MouseEvent) => !ref.current?.contains(e.target as Node) && close.current();
    window.addEventListener("mousedown", onDown);
    return () => window.removeEventListener("mousedown", onDown);
  }, []);
  const [query, setQuery] = useState("");
  const [index, setIndex] = useState(0);
  const typed = query.trim() !== "";
  const recent = useMemo(() => props.recent.filter((p) => props.files.includes(p)), [props.recent, props.files]);
  const hits = useMemo(
    () => (typed ? fuzzyFiles(query, props.files, shownMax, recent) : (recent.length > 0 ? recent : props.files).slice(0, shownMax).map((path) => ({ path, name: [], dir: [], score: 0 }))),
    [typed, query, props.files, recent],
  );
  const selected = Math.min(index, hits.length - 1);
  const list = useRef<HTMLUListElement>(null);
  useEffect(() => {
    list.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: "nearest" });
  }, [selected]);
  const choose = (path: string | undefined) => {
    if (!path) return;
    props.onOpen(path);
    props.onClose();
  };
  const head = typed ? "Files" : recent.length > 0 ? "Recently opened" : "Files";
  const info = typed ? `${count(hits.length)}${hits.length === shownMax ? "+" : ""} ${hits.length === 1 ? "match" : "matches"} · ${count(props.files.length)} files` : recent.length > 0 ? "this browser · ● unsaved" : `${count(props.files.length)} files`;
  return (
    <div
      ref={ref}
      role="dialog"
      aria-label="Go to file"
      className="absolute top-11 left-1/2 z-40 w-150 max-w-[calc(100%-2rem)] -translate-x-1/2 rounded-md border border-border bg-popover p-1 text-xs text-popover-foreground shadow-lg"
    >
      <label className="m-0.5 mb-1 flex h-8 items-center gap-1.5 rounded-md border border-ring bg-background px-2 text-sm outline-2 outline-ring/25">
        <SearchIcon width={14} height={14} className="shrink-0 text-muted-foreground" />
        <input
          autoFocus
          aria-label="Go to file"
          placeholder="Go to file – name or path, e.g. ordexp or work/imp"
          value={query}
          onChange={(e) => {
            setQuery(e.target.value);
            setIndex(0);
          }}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown") setIndex(Math.min(selected + 1, hits.length - 1));
            else if (e.key === "ArrowUp") setIndex(Math.max(selected - 1, 0));
            else if (e.key === "Enter") choose(hits[selected]?.path);
            else if (e.key === "Escape") props.onClose();
            else return;
            e.preventDefault();
          }}
          className="min-w-0 flex-1 border-0 bg-transparent text-sm outline-none"
        />
        <kbd className="rounded-[3px] border border-border bg-background px-1 font-mono text-[10px] text-muted-foreground">{keyHint("quickOpen")}</kbd>
      </label>
      <div className="flex px-2 pt-1.5 pb-0.5 text-[10px] font-semibold tracking-wider text-muted-foreground uppercase">
        {head}
        <span className="ml-auto font-normal tracking-normal normal-case">{info}</span>
      </div>
      <ul ref={list} role="listbox" aria-label="Files" className="m-0 max-h-[50vh] list-none overflow-auto p-0">
        {hits.map((h, i) => {
          const open = props.tabs.includes(h.path);
          const tag = typed ? (recent.includes(h.path) ? "recent" : null) : open ? "open" : null;
          return (
            <li
              key={h.path}
              role="option"
              aria-selected={i === selected}
              title={h.path}
              onMouseEnter={() => setIndex(i)}
              onClick={() => choose(h.path)}
              className={"flex h-7.5 cursor-default items-center gap-2 rounded-sm px-2 whitespace-nowrap " + (i === selected ? "bg-accent text-accent-foreground" : "")}
            >
              <KindIcon kind={kindOf(h.path)} width={15} height={15} className="shrink-0 text-muted-foreground" />
              <span className="shrink-0 font-semibold">
                <Letters text={tabName(h.path)} hits={h.name} />
              </span>
              <span className="min-w-0 flex-1 truncate font-mono text-[10px] text-muted-foreground">
                <Letters text={dirOf(h.path)} hits={h.dir} />
              </span>
              {(tag || props.dirty.has(h.path)) && (
                <span className="rounded-full border border-border px-1.5 text-[10px] text-muted-foreground">
                  {[tag, props.dirty.has(h.path) ? "●" : null].filter(Boolean).join(" ")}
                </span>
              )}
            </li>
          );
        })}
        {hits.length === 0 && <li className="px-2 py-1.5 text-muted-foreground">No file matches “{query.trim()}”</li>}
      </ul>
      <div className="mt-1 flex items-center gap-2 border-t border-border px-2 pt-1.5 pb-0.5 text-[10px] text-muted-foreground">
        <span>↑↓ choose · Enter opens · Esc closes</span>
        <span className="flex-1" />
        <span>
          Search the content:{" "}
          <kbd className="rounded-[3px] border border-border bg-background px-1 font-mono text-[10px]">{keyHint("searchProject")}</kbd>
        </span>
      </div>
    </div>
  );
}
