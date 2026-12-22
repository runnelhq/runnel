import { Fragment, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { groups, isMac, matches, shortcuts, shownChords, shownKeys, typing, type Shortcut, type ShortcutGroup } from "../shortcuts";
import { CloseIcon, SearchIcon } from "./Icons";
import { useReturnFocus } from "./returnFocus";

/**
 * The overview of the keyboard shortcuts (mockup design/mockups/e29-shortcuts.html): a modal dialog with a
 * search over action, place and keys, the shortcuts in groups, on macOS with ⌘ ⇧ ⌥. Opens with "?" (not
 * while typing), Ctrl+/ and the keyboard in the header; Esc closes it. The rows only show the shortcuts,
 * they do not run them (decision for mockup E29).
 */
export function ShortcutsDialog(props: { onClose: () => void; mac?: boolean }) {
  useReturnFocus();
  const mac = props.mac ?? isMac;
  const [query, setQuery] = useState("");
  const input = useRef<HTMLInputElement>(null);
  const close = useRef(props.onClose);
  close.current = props.onClose;

  useEffect(() => {
    input.current?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.preventDefault();
      close.current();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const all = Object.values(shortcuts) as Shortcut[];
  const q = query.trim().toLowerCase();
  const shown = useMemo(
    () =>
      all.filter((s) => {
        if (!q) return true;
        const chords = shownChords(s, mac);
        const keys = [...chords, ...chords.map((c) => shownKeys(c, mac).join(mac ? "" : "+"))].join(" ").toLowerCase();
        return `${s.label} ${s.where ?? ""}`.toLowerCase().includes(q) || keys.includes(q);
      }),
    [all, q, mac],
  );
  const byGroup = groups.map((g) => [g, shown.filter((s) => s.group === g)] as [ShortcutGroup, Shortcut[]]).filter(([, l]) => l.length > 0);

  return (
    <div className="fixed inset-0 z-50 bg-tiefe-950/45" onMouseDown={(e) => e.target === e.currentTarget && props.onClose()}>
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="shortcuts-title"
        className="absolute top-13 left-1/2 flex max-h-[calc(100%-84px)] w-220 max-w-[calc(100%-32px)] -translate-x-1/2 flex-col overflow-hidden rounded-xl border border-border bg-popover text-popover-foreground shadow-lg"
      >
        <div className="flex h-12 flex-none items-center gap-2.5 pr-3 pl-5">
          <h2 id="shortcuts-title" className="m-0 text-base font-semibold">
            Keyboard shortcuts
          </h2>
          <button
            type="button"
            aria-label="Close"
            title="Close (Esc)"
            onClick={props.onClose}
            className="ml-auto inline-grid size-7 cursor-pointer place-items-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground"
          >
            <CloseIcon width={15} height={15} />
          </button>
        </div>
        <label className="mx-5 mb-3 flex h-8.5 flex-none items-center gap-2 rounded-md border border-input bg-background px-2.5 text-sm focus-within:border-ring focus-within:ring-3 focus-within:ring-ring/25">
          <SearchIcon width={15} height={15} className="flex-none text-muted-foreground" />
          <input
            ref={input}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search actions or keys"
            aria-label="Search actions or keys"
            className="min-w-0 flex-1 bg-transparent outline-none placeholder:text-muted-foreground"
          />
          <span className="text-2xs whitespace-nowrap text-muted-foreground" aria-live="polite">
            {q ? `${shown.length} of ${all.length}` : `${all.length} shortcuts`}
          </span>
        </label>
        <div className="min-h-0 flex-1 columns-2 gap-x-8 overflow-auto border-t border-border px-5 pt-1 pb-4" data-testid="shortcuts">
          {byGroup.length === 0 && <p className="m-0 pt-3 text-xs text-muted-foreground">No shortcut matches “{query.trim()}”.</p>}
          {byGroup.map(([g, list]) => (
            <section key={g} className="break-inside-avoid pt-2.5">
              <h3 className="label-caps m-0 mb-1">{g}</h3>
              {list.map((s) => (
                <div
                  key={s.label}
                  className="-mx-1.5 flex min-h-6.5 items-center gap-3 rounded-sm px-1.5 text-xs [&+&]:border-t [&+&]:border-border/60"
                >
                  <span className="min-w-0 flex-1">
                    <Marked text={s.label} q={q} />
                    {s.where && (
                      <>
                        <br />
                        <small className="text-2xs text-muted-foreground">
                          <Marked text={s.where} q={q} />
                        </small>
                      </>
                    )}
                  </span>
                  <Keys chords={shownChords(s, mac)} mac={mac} />
                </div>
              ))}
            </section>
          ))}
        </div>
        <div className="flex h-9 flex-none items-center gap-4 border-t border-border bg-muted px-5 text-2xs whitespace-nowrap text-muted-foreground">
          <span>{mac ? "Shown for macOS" : "Shown for Windows and Linux"}</span>
          <span className="flex-1" />
          <span className="inline-flex items-center gap-1">
            Open with <Keys chords={shortcuts.shortcuts.keys} mac={mac} />
          </span>
          <span className="inline-flex items-center gap-1">
            <Kbd>Esc</Kbd> closes
          </span>
        </div>
      </div>
    </div>
  );
}

/** The keys of the alternatives: a cap per key, "+" between them (not on macOS), "or" between alternatives. */
function Keys(props: { chords: string[]; mac: boolean }) {
  return (
    <span className="inline-flex flex-none items-center gap-1 text-2xs whitespace-nowrap text-muted-foreground">
      {props.chords.map((chord, i) => (
        <Fragment key={chord}>
          {i > 0 && <span>or</span>}
          {chord.split(" ").map((part, j) => (
            <Fragment key={j}>
              {j > 0 && " "}
              {shownKeys(part, props.mac).map((k, n) => (
                <Fragment key={n}>
                  {n > 0 && !props.mac && <span>+</span>}
                  <Kbd sym={props.mac && k !== part && k.length === 1}>{k}</Kbd>
                </Fragment>
              ))}
            </Fragment>
          ))}
        </Fragment>
      ))}
    </span>
  );
}

function Kbd(props: { children: ReactNode; sym?: boolean }) {
  return (
    <kbd
      className={`inline-grid h-5 min-w-5 place-items-center rounded-[4px] border border-b-2 border-border bg-muted px-1.25 leading-none text-foreground ${props.sym ? "font-sans text-[13px]" : "font-mono text-[11px]"}`}
    >
      {props.children}
    </kbd>
  );
}

/** The text with the matches of the search marked. */
function Marked(props: { text: string; q: string }) {
  if (!props.q) return props.text;
  const lower = props.text.toLowerCase();
  const out: ReactNode[] = [];
  let at = 0;
  for (let i = lower.indexOf(props.q); i >= 0; i = lower.indexOf(props.q, at)) {
    out.push(props.text.slice(at, i), <mark key={i} className="rounded-[2px] bg-ring/22 px-px text-inherit">{props.text.slice(i, i + props.q.length)}</mark>);
    at = i + props.q.length;
  }
  out.push(props.text.slice(at));
  return out;
}

/** Opens the overview with "?" (not while typing) and Ctrl+/ (also while typing). */
export function useShortcutsKey(open: () => void) {
  const latest = useRef(open);
  latest.current = open;
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || !matches(e, "shortcuts")) return;
      if (e.key === "?" && typing(e.target)) return;
      if (document.querySelector('[aria-modal="true"]')) return; // not over another dialog
      e.preventDefault();
      latest.current();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
}
