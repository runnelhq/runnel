import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import { apiBase } from "./api";
import { tabsKey } from "./tabmemory";

/**
 * Open a file quickly and search the project (mockup E28, design/mockups/e28-search.html): the
 * search over GET /search (E28a), the state of the tab "Search" shared by all panels below, the
 * recently opened files and the fuzzy match of quick open.
 */

/** A line with matches; positions count UTF-16 code units, as strings in the browser do. */
export interface SearchLine {
  line: number;
  text: string;
  /** Position of text in the line, for a long line cut around its matches. */
  offset?: number;
  ranges: [number, number][];
}

export interface SearchFile {
  path: string;
  matches: number;
  lines: SearchLine[];
}

export interface SearchResult {
  files: SearchFile[];
  matches: number;
  searched: number;
  truncated?: boolean;
}

export interface SearchOptions {
  query: string;
  caseSensitive: boolean;
  word: boolean;
  regex: boolean;
  files: string;
}

/** Searches the text files of the project; a query that cannot be searched throws its reason. */
export async function searchProject(o: SearchOptions, signal?: AbortSignal): Promise<SearchResult> {
  const q = new URLSearchParams({ q: o.query });
  if (o.caseSensitive) q.set("case", "1");
  if (o.word) q.set("word", "1");
  if (o.regex) q.set("regex", "1");
  if (o.files.trim()) q.set("files", o.files);
  const res = await fetch(`${apiBase}/search?${q}`, { headers: { Accept: "application/json" }, signal });
  if (!res.ok) {
    let msg = `${res.status} ${res.statusText}`;
    try {
      msg = ((await res.json()) as { error?: string }).error ?? msg;
    } catch {
      // body is not JSON
    }
    throw new Error(msg);
  }
  return (await res.json()) as SearchResult;
}

/** One match of a search: where it is and which of all matches it is. */
export interface SearchMatch {
  path: string;
  line: number;
  /** Position in the line (UTF-16), [from, to). */
  from: number;
  to: number;
}

/** All matches of a result in order, for F4 and Shift+F4. */
export function allMatches(r: SearchResult | null): SearchMatch[] {
  if (!r) return [];
  return r.files.flatMap((f) =>
    f.lines.flatMap((l) => l.ranges.map(([a, b]) => ({ path: f.path, line: l.line, from: (l.offset ?? 0) + a, to: (l.offset ?? 0) + b }))),
  );
}

/** "1,000" with the separator of English. */
export const count = (n: number) => n.toLocaleString("en-US");

/** The state of the search in the project, shared by the panels below the files. */
export interface ProjectSearch {
  /** The tab "Search" is open. */
  open: boolean;
  /** Changes with every request to focus the search field (Ctrl+Shift+F). */
  focusSeq: number;
  options: SearchOptions;
  result: SearchResult | null;
  /** All matches of the result in order (allMatches). */
  matches: SearchMatch[];
  error: string | null;
  loading: boolean;
  /** Files whose matches are collapsed. */
  collapsed: Set<string>;
  /** The match shown last (index into allMatches) and how often one was shown. */
  current: { index: number; seq: number } | null;
  /** Panels below files that show the tab now; without one, the editor shows the search alone. */
  hosts: number;
  show: () => void;
  close: () => void;
  toggle: () => void;
  setOptions: (o: Partial<SearchOptions>) => void;
  again: () => void;
  clear: () => void;
  setCollapsed: (c: Set<string>) => void;
  /** Opens a match: i is its index into allMatches. */
  go: (i: number) => void;
  /** F4 and Shift+F4: the next or previous match. */
  step: (by: 1 | -1) => void;
  host: () => () => void;
}

export const SearchContext = createContext<ProjectSearch | null>(null);
export const useProjectSearch = () => useContext(SearchContext);

/** Waits this long after typing before searching. */
const searchDelay = 300;

/** The search of the project with its state; onMatch opens a file at a match. */
export function useSearchState(onMatch: (m: SearchMatch) => void): ProjectSearch {
  const [open, setOpen] = useState(false);
  const [focusSeq, setFocusSeq] = useState(0);
  const [options, setOpts] = useState<SearchOptions>({ query: "", caseSensitive: false, word: false, regex: false, files: "" });
  const [result, setResult] = useState<SearchResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const [current, setCurrent] = useState<{ index: number; seq: number } | null>(null);
  const [hosts, setHosts] = useState(0);
  const [again, setAgain] = useState(0);
  const onMatchRef = useRef(onMatch);
  onMatchRef.current = onMatch;

  useEffect(() => {
    if (!options.query) {
      setResult(null);
      setError(null);
      setLoading(false);
      return;
    }
    const ctl = new AbortController();
    setLoading(true);
    const timer = setTimeout(() => {
      searchProject(options, ctl.signal).then(
        (r) => {
          setResult(r);
          setError(null);
          setCurrent(null);
          setLoading(false);
        },
        (err: unknown) => {
          if (ctl.signal.aborted) return;
          setResult(null);
          setError(err instanceof Error ? err.message : String(err));
          setLoading(false);
        },
      );
    }, searchDelay);
    return () => {
      clearTimeout(timer);
      ctl.abort();
    };
  }, [options, again]);

  const matches = useMemo(() => allMatches(result), [result]);
  const go = useCallback(
    (i: number) => {
      const m = matches[i];
      if (!m) return;
      setCurrent((c) => ({ index: i, seq: (c?.seq ?? 0) + 1 }));
      onMatchRef.current(m);
    },
    [matches],
  );
  const step = useCallback(
    (by: 1 | -1) => {
      if (matches.length === 0) return;
      const i = current ? (current.index + by + matches.length) % matches.length : by === 1 ? 0 : matches.length - 1;
      go(i);
    },
    [matches, current, go],
  );
  const show = useCallback(() => {
    setOpen(true);
    setFocusSeq((s) => s + 1);
  }, []);
  const host = useCallback(() => {
    setHosts((h) => h + 1);
    return () => setHosts((h) => h - 1);
  }, []);
  return {
    open,
    focusSeq,
    options,
    result,
    matches,
    error,
    loading,
    collapsed,
    current,
    hosts,
    show,
    close: useCallback(() => setOpen(false), []),
    toggle: useCallback(() => setOpen((o) => !o), []),
    setOptions: useCallback((o: Partial<SearchOptions>) => setOpts((cur) => ({ ...cur, ...o })), []),
    again: useCallback(() => setAgain((a) => a + 1), []),
    clear: useCallback(() => {
      setOpts((cur) => ({ ...cur, query: "" }));
      setCollapsed(new Set());
      setCurrent(null);
    }, []),
    setCollapsed,
    go,
    step,
    host,
  };
}

// ---------- Recently opened files (quick open with an empty field) ----------

/** At most this many recently opened files are remembered, per browser and project. */
export const maxRecent = 30;

const recentKey = (dir: string) => tabsKey(dir).replace("runnel.tabs.", "runnel.recent.");

export function loadRecent(dir: string): string[] {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(recentKey(dir)) ?? "[]");
    return Array.isArray(v) ? v.filter((p): p is string => typeof p === "string").slice(0, maxRecent) : [];
  } catch {
    return [];
  }
}

/** Puts path first in the recently opened files and returns them. */
export function rememberRecent(dir: string, path: string): string[] {
  const list = [path, ...loadRecent(dir).filter((p) => p !== path)].slice(0, maxRecent);
  try {
    localStorage.setItem(recentKey(dir), JSON.stringify(list));
  } catch {
    // not remembered
  }
  return list;
}

// ---------- Fuzzy match of quick open ----------

export interface FuzzyHit {
  path: string;
  score: number;
  /** Positions of the found letters in the name and in the folder. */
  name: number[];
  dir: number[];
}

const boundary = (s: string, i: number) => i === 0 || "/-_. ".includes(s[i - 1]);

/**
 * Finds the letters of query in this order in the path (upper and lower case are the same);
 * spaces in the query are ignored. The letters are looked for in the name first, otherwise
 * in the whole path. Consecutive letters, the start of words and the name count more.
 */
export function fuzzy(query: string, path: string): FuzzyHit | null {
  const q = query.toLowerCase().replace(/\s+/g, "").replaceAll("\\", "/");
  const slash = path.lastIndexOf("/");
  const dirLen = slash < 0 ? 0 : slash;
  if (!q) return { path, score: 0, name: [], dir: [] };
  const lower = path.toLowerCase();
  const find = (from: number): number[] | null => {
    const at: number[] = [];
    let i = from;
    for (const c of q) {
      const j = lower.indexOf(c, i);
      if (j < 0) return null;
      at.push(j);
      i = j + 1;
    }
    return at;
  };
  const inName = q.includes("/") ? null : find(slash + 1);
  const at = inName ?? find(0);
  if (!at) return null;
  let score = inName ? 40 : 0;
  at.forEach((p, k) => {
    if (k > 0 && at[k - 1] === p - 1) score += 8;
    if (boundary(lower, p)) score += 6;
  });
  score -= path.length / 20;
  return {
    path,
    score,
    name: at.filter((p) => p > slash).map((p) => p - slash - 1),
    dir: at.filter((p) => p < dirLen),
  };
}

/** The files matching query, best first, at most limit. */
export function fuzzyFiles(query: string, paths: string[], limit = 50, recent: string[] = []): FuzzyHit[] {
  const hits: FuzzyHit[] = [];
  for (const p of paths) {
    const h = fuzzy(query, p);
    if (!h) continue;
    // Recently opened files come a little earlier.
    const r = recent.indexOf(p);
    if (r >= 0) h.score += 4 - r / 10;
    hits.push(h);
  }
  hits.sort((a, b) => b.score - a.score || a.path.localeCompare(b.path));
  return hits.slice(0, limit);
}
