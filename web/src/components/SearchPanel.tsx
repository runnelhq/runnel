import { useEffect, useRef, useState, type ReactNode } from "react";
import { kindOf, tabName } from "../files";
import { count, useProjectSearch, type ProjectSearch, type SearchLine } from "../search";
import { keyHint, matches } from "../shortcuts";
import { ChevronIcon, CloseIcon, CollapseAllIcon, FilterIcon, InfoIcon, KindIcon, ReloadIcon, SearchIcon } from "./Icons";

/**
 * The tab "Search" in the panel below (mockup E28, Ctrl+Shift+F): a field with the toggles Aa
 * (match case), ab (whole word) and .* (regular expression), a filter for files, and the
 * matches grouped by file. A click on a match opens the file in the YAML view at that line.
 */

const dirOf = (path: string) => (path.includes("/") ? path.slice(0, path.lastIndexOf("/")) : "");

/** The number at the tab: all matches, with "+" when a limit stopped the search. */
export function searchBadge(s: ProjectSearch): string | null {
  if (!s.result || !s.options.query) return null;
  return count(s.result.matches) + (s.result.truncated ? "+" : "");
}

function Toggle(props: { label: string; title: string; pressed: boolean; underline?: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      aria-label={props.label}
      title={props.title}
      aria-pressed={props.pressed}
      onClick={props.onClick}
      className={
        "inline-grid h-5 min-w-5.5 cursor-pointer place-items-center rounded-sm border border-transparent bg-transparent px-1 font-mono text-2xs font-semibold text-muted-foreground hover:text-foreground aria-pressed:border-ring aria-pressed:bg-accent aria-pressed:text-accent-foreground" +
        (props.underline ? " underline underline-offset-2" : "")
      }
    >
      {props.children}
    </button>
  );
}

function ToolButton(props: { label: string; title: string; disabled?: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      title={props.title}
      aria-label={props.label}
      disabled={props.disabled}
      onClick={props.onClick}
      className="grid size-5.5 cursor-pointer place-items-center rounded-md border-0 bg-transparent text-muted-foreground hover:bg-muted hover:text-foreground disabled:cursor-default disabled:opacity-50 disabled:hover:bg-transparent"
    >
      {props.children}
    </button>
  );
}

/** The line of a match with its matches marked; a cut line starts with "…". */
function LineText(props: { line: SearchLine }) {
  const { text, ranges, offset } = props.line;
  const parts: ReactNode[] = [];
  let at = 0;
  ranges.forEach(([a, b], i) => {
    if (a > at) parts.push(text.slice(at, a));
    parts.push(
      <mark key={i} className="rounded-[2px] bg-ring/25 font-semibold text-inherit">
        {text.slice(a, b)}
      </mark>,
    );
    at = b;
  });
  parts.push(text.slice(at));
  return (
    <span className="truncate font-mono text-xs whitespace-pre">
      {offset ? <span className="text-muted-foreground">…</span> : null}
      {parts}
    </span>
  );
}

export function SearchPanel() {
  const s = useProjectSearch();
  const field = useRef<HTMLInputElement>(null);
  const focusSeq = s?.focusSeq;
  useEffect(() => {
    field.current?.focus();
    field.current?.select();
  }, [focusSeq]);
  if (!s) return null;
  const { options: o, result } = s;
  const toggles = {
    caseSensitive: () => s.setOptions({ caseSensitive: !o.caseSensitive }),
    word: () => s.setOptions({ word: !o.word }),
    regex: () => s.setOptions({ regex: !o.regex }),
  };
  const onKey = (e: React.KeyboardEvent) => {
    if (!matches(e, "searchOptions")) return;
    const k = e.code ? e.code.slice(-1).toLowerCase() : e.key.toLowerCase();
    if (k === "c") toggles.caseSensitive();
    else if (k === "w") toggles.word();
    else if (k === "r") toggles.regex();
    else return;
    e.preventDefault();
  };
  const files = result?.files ?? [];
  const query = o.query !== "";
  let index = 0;
  return (
    <div className="flex min-h-0 flex-1 flex-col" onKeyDown={onKey}>
      <div className="flex shrink-0 items-center gap-2 border-t border-border px-3 py-1.5">
        <label className="flex h-7 min-w-0 flex-[1_1_360px] items-center gap-1.5 rounded-md border border-input bg-background pr-1 pl-2 text-xs focus-within:border-ring focus-within:outline-2 focus-within:outline-ring/25">
          <SearchIcon width={14} height={14} className="shrink-0 text-muted-foreground" />
          <input
            ref={field}
            aria-label="Search in project"
            placeholder="Search in project"
            spellCheck={false}
            value={o.query}
            onChange={(e) => s.setOptions({ query: e.target.value })}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                e.preventDefault();
                s.step(e.shiftKey ? -1 : 1);
              }
            }}
            className="min-w-0 flex-1 border-0 bg-transparent font-mono text-xs outline-none"
          />
          <Toggle label="Match case" title={`Match case (${keyHint("searchOptions", undefined, 0)})`} pressed={o.caseSensitive} onClick={toggles.caseSensitive}>
            Aa
          </Toggle>
          <Toggle label="Whole word" title={`Whole word (${keyHint("searchOptions", undefined, 1)})`} pressed={o.word} underline onClick={toggles.word}>
            ab
          </Toggle>
          <Toggle label="Regular expression" title={`Regular expression (${keyHint("searchOptions", undefined, 2)})`} pressed={o.regex} onClick={toggles.regex}>
            .*
          </Toggle>
        </label>
        <label
          title="Globs separated by commas; ! excludes"
          className="flex h-7 min-w-0 flex-[0_1_300px] items-center gap-1.5 rounded-md border border-input bg-background px-2 text-xs focus-within:border-ring focus-within:outline-2 focus-within:outline-ring/25"
        >
          <FilterIcon width={14} height={14} className="shrink-0 text-muted-foreground" />
          <input
            aria-label="Files to include"
            placeholder="Files to include, e.g. workflows/**, !data/**"
            spellCheck={false}
            value={o.files}
            onChange={(e) => s.setOptions({ files: e.target.value })}
            className="min-w-0 flex-1 border-0 bg-transparent font-mono text-xs outline-none"
          />
        </label>
      </div>
      {result?.truncated && query && (
        <div className="mx-3 mb-1.5 flex shrink-0 items-center gap-2 rounded-md border border-border bg-muted px-2.5 py-1.5 text-xs" role="status">
          <InfoIcon width={14} height={14} className="shrink-0 text-muted-foreground" />
          <span>
            Showing the first <b>{count(result.matches)}</b> matches in <b>{count(files.length)}</b> files – refine the search
          </span>
          <small className="ml-auto text-[10px] text-muted-foreground">Text files up to 1 MB · no hidden folders</small>
        </div>
      )}
      <div className="flex h-7 shrink-0 items-center gap-2.5 px-3 text-xs whitespace-nowrap text-muted-foreground" data-testid="search-summary">
        {s.error ? (
          <span role="alert" className="truncate text-destructive">
            ✖ {s.error}
          </span>
        ) : !query ? (
          <span>Text files of the project up to 1 MB, no binary files or hidden folders</span>
        ) : !result ? (
          <span>Searching…</span>
        ) : result.matches === 0 ? (
          <span>
            No matches · {count(result.searched)} {result.searched === 1 ? "file" : "files"} searched
          </span>
        ) : (
          <>
            <span>
              <b className="font-medium text-foreground">
                {count(result.matches)}
                {result.truncated ? "+" : ""}
              </b>{" "}
              {result.matches === 1 && !result.truncated ? "match" : "matches"} in{" "}
              <b className="font-medium text-foreground">
                {count(files.length)}
                {result.truncated ? "+" : ""}
              </b>{" "}
              {files.length === 1 && !result.truncated ? "file" : "files"}
            </span>
            {!result.truncated && <span className="truncate">· text files up to 1 MB, no binary files or hidden folders</span>}
          </>
        )}
        {s.loading && result && <span aria-hidden="true">…</span>}
        <span className="flex-1" />
        <ToolButton label="Search again" title="Search again" disabled={!query} onClick={s.again}>
          <ReloadIcon width={14} height={14} />
        </ToolButton>
        <ToolButton label="Collapse all matches" title="Collapse all" disabled={files.length === 0} onClick={() => s.setCollapsed(new Set(files.map((f) => f.path)))}>
          <CollapseAllIcon width={14} height={14} />
        </ToolButton>
        <ToolButton label="Clear the search" title="Clear" disabled={!query} onClick={s.clear}>
          <CloseIcon width={14} height={14} />
        </ToolButton>
      </div>
      <div role="tree" aria-label="Search results" className="min-h-0 flex-1 overflow-auto border-t border-border py-1 text-xs">
        {query &&
          files.map((f) => {
            const closed = s.collapsed.has(f.path);
            const first = index;
            index += f.lines.reduce((n, l) => n + l.ranges.length, 0);
            let at = first;
            return (
              <div key={f.path} role="treeitem" aria-expanded={!closed} aria-label={f.path} aria-selected={false}>
                <div
                  onClick={() => {
                    const next = new Set(s.collapsed);
                    if (closed) next.delete(f.path);
                    else next.add(f.path);
                    s.setCollapsed(next);
                  }}
                  className="flex h-6.5 cursor-pointer items-center gap-1.5 px-3 whitespace-nowrap hover:bg-muted"
                  title={f.path}
                >
                  <ChevronIcon open={!closed} width={12} height={12} className="shrink-0 text-muted-foreground" />
                  <KindIcon kind={kindOf(f.path)} width={15} height={15} className="shrink-0 text-muted-foreground" />
                  <span className="font-semibold">{tabName(f.path)}</span>
                  <span className="truncate font-mono text-[10px] text-muted-foreground">{dirOf(f.path)}</span>
                  <span className="ml-auto inline-grid h-4 min-w-5 place-items-center rounded-full bg-secondary px-1.5 text-[10px] font-semibold text-secondary-foreground">
                    {f.matches}
                  </span>
                </div>
                {!closed && (
                  <div role="group">
                    {f.lines.map((l) => {
                      const i = at;
                      at += l.ranges.length;
                      const current = s.current !== null && s.current.index >= i && s.current.index < at;
                      return (
                        <div
                          key={l.line}
                          role="treeitem"
                          aria-selected={current}
                          aria-label={`${f.path} line ${l.line}`}
                          tabIndex={0}
                          onClick={() => s.go(i)}
                          onKeyDown={(e) => {
                            if (e.key !== "Enter") return;
                            e.preventDefault();
                            s.go(i);
                          }}
                          className={
                            "mx-1.5 grid h-6 cursor-pointer grid-cols-[44px_minmax(0,1fr)] items-center rounded-sm pr-1.5 pl-5.5 whitespace-nowrap outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset " +
                            (current ? "bg-accent text-accent-foreground" : "hover:bg-muted")
                          }
                        >
                          <span className={"pr-3 text-right font-mono text-[10px] tabular-nums " + (current ? "" : "text-muted-foreground")}>{l.line}</span>
                          <LineText line={l} />
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>
            );
          })}
      </div>
    </div>
  );
}

/** How long the note "Match 2 of 10" stays after a jump. */
const flashTime = 6000;

/**
 * The note at the top right of the YAML view after a jump to a match (mockup E28): which match
 * of all it is and how to get to the next one.
 */
export function MatchFlash(props: { path: string; show: boolean }) {
  const s = useProjectSearch();
  const cur = s?.current ?? null;
  const [visible, setVisible] = useState(false);
  const seq = cur?.seq;
  useEffect(() => {
    if (seq === undefined) return;
    setVisible(true);
    const t = setTimeout(() => setVisible(false), flashTime);
    return () => clearTimeout(t);
  }, [seq]);
  const m = cur && s ? s.matches[cur.index] : undefined;
  if (!s || !cur || !visible || !props.show || m?.path !== props.path) return null;
  return (
    <span
      role="status"
      data-testid="match-flash"
      className="absolute top-2 right-4 z-10 inline-flex h-6 items-center gap-1.5 rounded-full border border-border bg-card px-2.5 text-2xs text-muted-foreground shadow-sm"
    >
      Match{" "}
      <b className="font-semibold text-foreground">
        {count(cur.index + 1)} of {count(s.matches.length)}
        {s.result?.truncated ? "+" : ""}
      </b>{" "}
      · {keyHint("nextMatch", undefined, 0)} next · {keyHint("nextMatch", undefined, 1)} previous
    </span>
  );
}
