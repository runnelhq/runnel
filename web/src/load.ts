import { useCallback, useEffect, useEffectEvent, useState, useSyncExternalStore } from "react";

/**
 * What data of the server depends on. Whoever changes one of them calls reload; what is shown of
 * it names it (useLoad with on, useReloads) and follows.
 *
 * - server: connected (again): the server may have been restarted and files may have changed
 * - tree: files created, renamed or deleted, or a file saved that the explorer shows with more than its name
 * - project: project.yaml or an environment saved
 * - saved: any file without unsaved changes (again)
 * - catalog: the types of actions, transforms and connections, e.g. a plugin trusted
 * - secrets: values of secrets set or deleted
 * - runs: a run started or ended
 */
export type Source = "server" | "tree" | "project" | "saved" | "catalog" | "secrets" | "runs";

const versions = new Map<Source, number>();
const listeners = new Set<() => void>();

/** Loads again whatever depends on one of the sources. */
export function reload(...sources: Source[]) {
  for (const s of sources) versions.set(s, (versions.get(s) ?? 0) + 1);
  for (const l of listeners) l();
}

/** A number that changes whenever one of the sources is reloaded. */
export const reloads = (sources: Source[]): number => sources.reduce((n, s) => n + (versions.get(s) ?? 0), 0);

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => void listeners.delete(listener);
}

/** reloads for a component, which renders again when the number changes. */
export function useReloads(...sources: Source[]): number {
  return useSyncExternalStore(subscribe, () => reloads(sources));
}

/**
 * One request for all users of the data: its answer is kept until a source is reloaded, or tried
 * again on the next use if it failed.
 */
export function shared<T>(load: () => Promise<T>, ...on: Source[]): () => Promise<T> {
  let kept: { answer: Promise<T>; version: number } | null = null;
  return () => {
    const version = reloads(on);
    if (kept?.version === version) return kept.answer;
    const mine = { answer: load(), version };
    kept = mine;
    mine.answer.catch(() => {
      if (kept === mine) kept = null;
    });
    return mine.answer;
  };
}

/** Which data stays while other data loads: with another key (default: none), and after an error (default: none). */
export interface Keep {
  overKeys?: boolean;
  overErrors?: boolean;
}

export interface Loaded<T> {
  key: string;
  data: T | null;
  error: Error | null;
}

type Update<T> = (change: (last: Loaded<T> | null) => Loaded<T> | null) => void;

/**
 * Loads the data of key and passes the answer to update (after delay ms). The returned function
 * cancels it: an answer that comes later does not count.
 */
export function startLoad<T>(key: string, load: () => Promise<T>, update: Update<T>, keep: Keep = {}, delay = 0): () => void {
  let live = true;
  const start = () =>
    void load().then(
      (data) => live && update(() => ({ key, data, error: null })),
      (err: unknown) =>
        live &&
        update((last) => ({
          key,
          data: keep.overErrors && last && (keep.overKeys || last.key === key) ? last.data : null,
          error: err instanceof Error ? err : new Error(String(err)),
        })),
    );
  const timer = delay > 0 ? setTimeout(start, delay) : undefined;
  if (!timer) start();
  return () => {
    live = false;
    clearTimeout(timer);
  };
}

/**
 * Loads data of the server and loads it again when key or a source it depends on (on) changes,
 * after reload() and with focus also when the window gets the focus back. A key of null loads
 * nothing. The data stays while it loads again with the same key; keep says what else stays.
 * done: there was an answer for the key, data or an error (with overKeys for any key).
 */
export function useLoad<T>(
  key: string | null,
  load: () => Promise<T>,
  options: { on?: Source[]; focus?: boolean; keep?: Keep; delay?: number } = {},
): { data: T | null; error: Error | null; done: boolean; reload: () => void } {
  const { on = [], focus = false, keep = {}, delay } = options;
  const [state, setState] = useState<Loaded<T> | null>(null);
  const [asked, setAsked] = useState(0);
  const version = useReloads(...on);
  const again = useCallback(() => setAsked((n) => n + 1), []);
  const start = useEffectEvent((key: string) => startLoad(key, load, setState, keep, delay));
  useEffect(() => {
    if (key !== null) return start(key);
    setState(null);
  }, [key, version, asked]);
  useEffect(() => {
    if (!focus) return;
    window.addEventListener("focus", again);
    return () => window.removeEventListener("focus", again);
  }, [focus, again]);
  const current = state && key !== null && (keep.overKeys || state.key === key) ? state : null;
  return { data: current?.data ?? null, error: current?.error ?? null, done: !!current, reload: again };
}
