import { useRef, type KeyboardEvent, type ReactNode } from "react";
import type { ConnectionType } from "../catalog";
import { usePluginVersion } from "../help";
import { ConnectionTile } from "./HelpPanel";
import { CodeText } from "./help/parts";
import { ArrowLeftIcon, LockIcon, PlugIcon, SearchIcon } from "./Icons";
import { keyHint } from "../shortcuts";

/** The groups of New → Connection in their order (mockup E49); types of plugins come last. */
const groupLabels: [string, string][] = [
  ["files", "Files"],
  ["databases", "Databases"],
  ["web", "Web and mail"],
  ["plugins", "Plugins"],
  ["", "Other"],
];

/** The group of a type: from the catalog, Plugins for the types of plugins. */
function groupOf(c: ConnectionType): string {
  if (c.plugin) return "plugins";
  return groupLabels.some(([g]) => g === c.group) ? (c.group ?? "") : "";
}

/** Whether a type matches the search: its type, label or description. */
function matches(c: ConnectionType, query: string): boolean {
  const q = query.trim().toLowerCase();
  return !q || [c.type, c.label, c.description].some((s) => s.toLowerCase().includes(q));
}

/** The groups with the types that match the search, each sorted by label; empty groups are left out. */
export function groupTypes(types: ConnectionType[], query: string): { key: string; label: string; types: ConnectionType[] }[] {
  const shown = types.filter((c) => matches(c, query)).sort((a, b) => a.label.localeCompare(b.label));
  return groupLabels
    .map(([key, label]) => ({ key, label, types: shown.filter((c) => groupOf(c) === key) }))
    .filter((g) => g.types.length > 0);
}

/**
 * The choice of the type in New → Connection (mockup E49): on the left the types as a
 * compact list grouped by purpose with a search, only exceptions marked (No test, plugin);
 * on the right the chosen type with its description, the fields the new file fills in,
 * what Test connection does and its help. ↑ ↓ move through the list.
 */
export function ConnectionTypePick(props: {
  types: ConnectionType[];
  query: string;
  onQuery: (q: string) => void;
  chosen: ConnectionType | null;
  onChoose: (type: string) => void;
  /** The fields the new file fills in for the chosen type: name, value and whether it is a secret. */
  fields: { key: string; value: string; secret: boolean }[];
  onHelp: (type: string) => void;
  /** Enter in the search creates the file. */
  onEnter: () => void;
}) {
  const list = useRef<HTMLDivElement>(null);
  const groups = groupTypes(props.types, props.query);
  const flat = groups.flatMap((g) => g.types);
  const move = (e: KeyboardEvent) => {
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    e.preventDefault();
    if (flat.length === 0) return;
    const i = flat.findIndex((c) => c.type === props.chosen?.type);
    const next = flat[i < 0 ? 0 : Math.min(flat.length - 1, Math.max(0, i + (e.key === "ArrowDown" ? 1 : -1)))];
    props.onChoose(next.type);
    const row = list.current?.querySelector<HTMLElement>(`[data-type="${CSS.escape(next.type)}"]`);
    row?.scrollIntoView({ block: "nearest" });
    if (document.activeElement?.getAttribute("role") === "radio") row?.focus();
  };
  return (
    <div className="grid h-98 grid-cols-[300px_1fr] overflow-hidden rounded-md border border-border text-foreground" onKeyDown={move}>
      <div className="flex min-h-0 flex-col border-r border-border">
        <div className="border-b border-border p-2">
          <label className="flex h-7 items-center gap-1.5 rounded-md border border-input bg-background px-2 text-xs focus-within:border-ring focus-within:outline-2 focus-within:outline-ring/25">
            <SearchIcon width={14} height={14} className="shrink-0 text-muted-foreground" />
            <input
              value={props.query}
              onChange={(e) => props.onQuery(e.target.value)}
              onKeyDown={(e) => e.key === "Enter" && props.onEnter()}
              placeholder="Search types"
              aria-label="Search types"
              className="min-w-0 flex-1 bg-transparent outline-none placeholder:text-muted-foreground"
            />
          </label>
        </div>
        <div ref={list} role="radiogroup" aria-label="Type" className="overflow-auto pt-1 pb-2">
          {groups.map((g) => (
            <div key={g.key} role="group" aria-label={g.label}>
              <div className="flex items-center gap-1.5 px-3 pt-2 pb-1 text-2xs font-semibold tracking-[.06em] text-muted-foreground uppercase">
                {g.label}
                <span className="ml-auto font-medium tracking-normal">{g.types.length}</span>
              </div>
              {g.types.map((c) => (
                <TypeRow key={c.type} c={c} query={props.query} checked={props.chosen?.type === c.type} onCheck={() => props.onChoose(c.type)} />
              ))}
            </div>
          ))}
          {flat.length === 0 && <div className="px-4 py-6 text-center text-xs text-muted-foreground">No type matches “{props.query.trim()}”.</div>}
        </div>
      </div>
      <div className="min-w-0 overflow-auto px-4.5 py-4">
        {props.chosen ? (
          <TypeDetails c={props.chosen} fields={props.fields} onHelp={() => props.onHelp(props.chosen!.type)} />
        ) : (
          <div className="grid h-full place-items-center text-center text-xs text-muted-foreground">
            <div>
              <div className="mx-auto mb-2 grid size-10 place-items-center rounded-full bg-muted">
                <ArrowLeftIcon width={18} height={18} />
              </div>
              Choose the type of the system on the left.
              <br />
              <span className="text-2xs">Type to search, ↑ ↓ to move, F1 for its help.</span>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}

/** A small chip in a row or beside a field. */
function Chip(props: { title?: string; children: ReactNode }) {
  return (
    <span title={props.title} className="inline-flex h-4.5 shrink-0 items-center gap-0.75 rounded-full bg-secondary px-1.5 font-sans text-[10px] font-semibold text-secondary-foreground">
      {props.children}
    </span>
  );
}

/** The search in a label, marked. */
function Marked(props: { text: string; query: string }) {
  const q = props.query.trim().toLowerCase();
  const i = q ? props.text.toLowerCase().indexOf(q) : -1;
  if (i < 0) return <>{props.text}</>;
  return (
    <>
      {props.text.slice(0, i)}
      <mark className="rounded-xs bg-warning-soft text-inherit">{props.text.slice(i, i + q.length)}</mark>
      {props.text.slice(i + q.length)}
    </>
  );
}

/** One type in the list: sign, label, short note; No test and the plugin as exceptions. */
function TypeRow(props: { c: ConnectionType; query: string; checked: boolean; onCheck: () => void }) {
  const { c } = props;
  const version = usePluginVersion(c.plugin);
  const note = c.plugin ? `plugin ${c.plugin}${version ? ` ${version}` : ""}` : c.note;
  return (
    <button
      type="button"
      role="radio"
      aria-checked={props.checked}
      data-type={c.type}
      tabIndex={props.checked ? 0 : -1}
      onClick={props.onCheck}
      className="mx-1.5 flex h-8.5 w-[calc(100%-12px)] cursor-pointer items-center gap-2.25 rounded-md px-2 text-left hover:bg-muted aria-checked:bg-accent aria-checked:text-accent-foreground aria-checked:shadow-[inset_2px_0_0_var(--primary)]"
    >
      <ConnectionTile sign={c.icon} category={c.category} plugin={c.plugin} size={22} icon={13} radius="rounded-sm" />
      <span className="flex min-w-0 flex-1 items-baseline gap-1.5 overflow-hidden whitespace-nowrap">
        <b className="text-xs font-semibold">
          <Marked text={c.label} query={props.query} />
        </b>
        {note && <span className="overflow-hidden text-2xs text-ellipsis opacity-80">{note}</span>}
      </span>
      {!c.test && <Chip title="Test connection is not offered for this type">No test</Chip>}
      {c.plugin && (
        <Chip title={`A type of the plugin ${c.plugin}`}>
          <PlugIcon width={11} height={11} />
        </Chip>
      )}
    </button>
  );
}

/** The chosen type: description, the fields of the new file, Test connection and Help (F1). */
function TypeDetails(props: { c: ConnectionType; fields: { key: string; value: string; secret: boolean }[]; onHelp: () => void }) {
  const { c } = props;
  const version = usePluginVersion(c.plugin);
  return (
    <div data-testid="chosen-type">
      <div className="flex items-start gap-3">
        <ConnectionTile sign={c.icon} category={c.category} plugin={c.plugin} size={40} icon={22} radius="rounded-lg" />
        <div className="min-w-0">
          <h3 className="m-0 text-md font-semibold">{c.label}</h3>
          <div className="font-mono text-2xs text-muted-foreground">
            type: {c.type}
            {c.plugin && ` · plugin ${c.plugin}${version ? ` ${version}` : ""}`}
          </div>
        </div>
        <button
          type="button"
          aria-label={`Help for ${c.label}`}
          title={`Help for ${c.label} (${keyHint("help")})`}
          onClick={props.onHelp}
          className="ml-auto inline-flex h-6 shrink-0 cursor-pointer items-center gap-1.5 rounded-md border border-input bg-background px-2 text-2xs font-medium hover:bg-muted"
        >
          Help <kbd className="font-mono text-[10px] opacity-75">F1</kbd>
        </button>
      </div>
      <div className="mt-2.5 mb-3.5 text-xs">{c.description}</div>
      {props.fields.length > 0 && (
        <>
          <div className="mb-1.5 text-2xs font-semibold tracking-[.06em] text-muted-foreground uppercase">The new file fills in</div>
          <div data-testid="new-fields" className="mb-1.5 grid grid-cols-[max-content_1fr] gap-x-3 gap-y-1 text-xs">
            {props.fields.map((f) => (
              <FieldRow key={f.key} name={f.key} value={f.value} secret={f.secret} />
            ))}
          </div>
        </>
      )}
      <div className="mb-3.5 text-2xs text-muted-foreground">
        {props.fields.length > 0 ? "Examples to replace; the form" : "The form"} shows the other fields of {c.label} next.
      </div>
      <div data-testid="chosen-test" className="flex items-start gap-2.5 rounded-md bg-muted px-2.75 py-2.25 text-2xs">
        <span className="pt-px text-muted-foreground">
          <PlugIcon width={14} height={14} />
        </span>
        {c.test ? (
          <span>
            <b className="font-semibold">Test connection:</b> <CodeText text={c.test} names={Object.keys(c.schema?.properties ?? {})} />
          </span>
        ) : (
          <span>
            <b className="font-semibold">No test for {c.label}.</b> Test connection is not offered for this type.
          </span>
        )}
      </div>
    </div>
  );
}

/** A field of the new file with its example; a secret with its chip. */
function FieldRow(props: { name: string; value: string; secret: boolean }) {
  return (
    <>
      <span className="font-mono">{props.name}</span>
      <span className="overflow-hidden font-mono text-ellipsis whitespace-nowrap text-muted-foreground">
        {props.secret && (
          <Chip>
            <LockIcon width={11} height={11} />
            secret
          </Chip>
        )}{" "}
        {props.value}
      </span>
    </>
  );
}
