import { useState, type ReactNode } from "react";
import { tileColor, type Descriptor } from "../../catalog";
import { namedOutputs, type ExecutorOutput } from "../../mapping";
import type { LinkKind } from "../../workflow";
import { ActionIcon, SearchIcon, TrashIcon } from "../Icons";
import type { LinkEdgeData } from "../LinkEdge";
import { linkColors, linkSymbols, type SettableKind } from "../LinkKinds";

const workflowKinds: [SettableKind, string, string?][] = [
  ["success", "On success"],
  ["failure", "On failure"],
  ["always", "Always"],
];
/** Pipeline links, with the key that chooses them while the menu is open. */
export const pipelineKinds: [SettableKind, string, string?][] = [
  ["data", "Data", "D"],
  ["error", "Error", "E"],
  ["info", "Info", "I"],
];

/** The keys that choose the outputs of an executor while the menu is open (mockup S56b, state exlink). */
const outputKeys: Record<Exclude<ExecutorOutput, "main">, string> = { results: "R", rows: "W", outputs: "O" };

/** The outputs of an executor of type in the link menu, with the key that chooses them (mockup S56b, state exlink). */
export function executorOutputs(type: string | undefined): [ExecutorOutput, string, string][] {
  return [["main", "main", "records unchanged"], ...namedOutputs(type).map((o): [ExecutorOutput, string, string] => [o, o, outputKeys[o]])];
}

/** The link menu (mockup E6b): its kind, "Insert step…" (mockup E22) and delete. */
export function LinkMenu(props: { data: LinkEdgeData; kind: LinkKind; info: boolean; pipeline: boolean; x: number; y: number }) {
  const { data, kind, info, pipeline, x, y } = props;
  // From an executor, the outputs take the place of "Data" (mockup S56b, state exlink).
  const kinds = pipeline ? pipelineKinds.filter(([k]) => (k !== "info" || data.infoTarget || info) && !(k === "data" && data.executor)) : workflowKinds;
  return (
    <div
      role="menu"
      aria-label="Link"
      className="nodrag nopan pointer-events-auto absolute z-10 w-63 rounded-lg border border-border bg-popover p-1 text-sm text-popover-foreground shadow-md"
      style={{ transform: `translate(-50%, 0) translate(${x}px, ${y + 16}px)` }}
    >
      {data.executor && <OutputItems data={data} kind={kind} />}
      {kinds.map(([k, label, key]) => (
        <button
          key={k}
          type="button"
          role="menuitemradio"
          aria-checked={kind === k}
          onClick={() => data.onKind?.(k)}
          className="flex h-7.5 w-full cursor-pointer items-center gap-2.5 rounded-sm border-0 bg-transparent px-2 text-left hover:bg-muted aria-checked:bg-accent aria-checked:text-accent-foreground"
        >
          <span
            className={"grid size-4.5 place-items-center rounded-full border-[1.5px] border-current bg-card text-[10px] font-bold" + (k === "info" ? " border-dotted" : "")}
            style={{ color: linkColors[k] }}
          >
            {k === "data" ? "→" : linkSymbols[k]}
          </span>
          {label}
          {kind === k && <span className="ml-auto font-mono text-[10px] text-muted-foreground">✓</span>}
          {key && <span className={(kind === k ? "ml-2" : "ml-auto") + " font-mono text-[10px] text-muted-foreground"}>{key}</span>}
        </button>
      ))}
      <hr className="mx-0 my-1 border-0 border-t border-border" />
      {data.insertable && data.onInsert && <InsertStep types={data.insertable} pipeline={pipeline} onInsert={data.onInsert} />}
      <button
        type="button"
        role="menuitem"
        onClick={data.onDelete}
        className="flex h-7.5 w-full cursor-pointer items-center gap-2.5 rounded-sm border-0 bg-transparent px-2 text-left text-destructive hover:bg-muted"
      >
        <TrashIcon width={14} height={14} />
        Delete link
        <span className="ml-auto font-mono text-[10px] text-muted-foreground">Del</span>
      </button>
    </div>
  );
}

/** The outputs of an executor as entries of the link menu, then a line before the error link. */
function OutputItems(props: { data: LinkEdgeData; kind: LinkKind }) {
  const { data, kind } = props;
  return (
    <>
      {executorOutputs(data.executor).map(([o, label, note]) => {
        const on = kind === "data" && data.output === o;
        return (
          <button
            key={o}
            type="button"
            role="menuitemradio"
            aria-checked={on}
            onClick={() => data.onOutput?.(o)}
            className="flex h-7.5 w-full cursor-pointer items-center gap-2.5 rounded-sm border-0 bg-transparent px-2 text-left hover:bg-muted aria-checked:bg-accent aria-checked:text-accent-foreground"
          >
            <span className="grid size-4.5 place-items-center rounded-full border-[1.5px] border-current bg-card text-[10px] font-bold" style={{ color: linkColors.data }}>
              →
            </span>
            {label}
            <span className="ml-auto font-mono text-[10px] text-muted-foreground">{on ? "✓" : note}</span>
          </button>
        );
      })}
      <hr className="mx-0 my-1 border-0 border-t border-border" />
    </>
  );
}

/** Marks the part of a text that matches the search. */
function marked(text: string, q: string): ReactNode {
  const i = q ? text.toLowerCase().indexOf(q) : -1;
  if (i < 0) return text;
  return (
    <>
      {text.slice(0, i)}
      <b className="underline underline-offset-2">{text.slice(i, i + q.length)}</b>
      {text.slice(i + q.length)}
    </>
  );
}

/**
 * "Insert step…" in the link menu (mockup E22, state "menu"): a search over the types of
 * the palette that can go between two steps; ↑↓ choose, Enter inserts, Esc closes.
 */
function InsertStep(props: { types: Descriptor[]; pipeline: boolean; onInsert: (type: string) => void }) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  const q = query.trim().toLowerCase();
  const matches = props.types.filter((d) => !q || d.label.toLowerCase().includes(q) || d.type.toLowerCase().includes(q)).slice(0, 8);
  const at = Math.min(active, Math.max(0, matches.length - 1));
  return (
    <>
      <button
        type="button"
        role="menuitem"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className={
          "flex h-7.5 w-full cursor-pointer items-center gap-2.5 rounded-sm border-0 px-2 text-left hover:bg-muted " +
          (open ? "bg-accent font-medium text-accent-foreground" : "bg-transparent")
        }
      >
        <span aria-hidden className="grid size-4.5 place-items-center text-muted-foreground">
          ⊕
        </span>
        Insert step…
      </button>
      {open && (
        <div className="px-1 pt-1.5 pb-1">
          <label className="flex h-7 items-center gap-1.5 rounded-md border border-input bg-background px-2 text-muted-foreground">
            <SearchIcon width={14} height={14} />
            <input
              autoFocus
              value={query}
              aria-label={`Search ${props.pipeline ? "transforms" : "actions"} to insert`}
              placeholder={`Search ${props.pipeline ? "transforms" : "actions"}`}
              onChange={(e) => {
                setQuery(e.target.value);
                setActive(0);
              }}
              onKeyDown={(e) => {
                if (e.key === "ArrowDown" || e.key === "ArrowUp") {
                  e.preventDefault();
                  setActive(Math.max(0, Math.min(matches.length - 1, at + (e.key === "ArrowDown" ? 1 : -1))));
                }
                if (e.key === "Enter" && matches[at]) {
                  e.preventDefault();
                  props.onInsert(matches[at].type);
                }
              }}
              className="min-w-0 flex-1 border-0 bg-transparent text-foreground outline-none"
            />
          </label>
          <ul role="listbox" aria-label="Steps to insert" className="m-0 mt-1 max-h-60 list-none overflow-auto p-0">
            {matches.map((d, i) => (
              <li
                key={d.type}
                role="option"
                aria-selected={i === at}
                onMouseEnter={() => setActive(i)}
                onClick={() => props.onInsert(d.type)}
                className={"flex h-9.5 cursor-pointer items-center gap-2 rounded-sm px-2 " + (i === at ? "bg-accent text-accent-foreground" : "")}
              >
                <span className="grid size-5.5 shrink-0 place-items-center rounded-sm" style={{ background: tileColor(d), color: "var(--rn-tiefe-0)" }}>
                  <ActionIcon type={d.type} known width={13} height={13} />
                </span>
                <span className="min-w-0 leading-tight">
                  <span className="block truncate">{marked(d.label, q)}</span>
                  <span className="block truncate font-mono text-[10px] text-muted-foreground">{marked(d.type, q)}</span>
                </span>
                {i === at && <span className="ml-auto font-mono text-[10px] text-muted-foreground">Enter</span>}
              </li>
            ))}
            {matches.length === 0 && <li className="px-2 py-1.5 text-xs text-muted-foreground">No {props.pipeline ? "transform" : "action"} matches “{query}”</li>}
          </ul>
          <p className="m-0 mt-1 flex gap-2.5 border-t border-border px-2 pt-1.5 text-2xs text-muted-foreground">
            <span>
              <kbd className="font-mono">↑↓</kbd> choose
            </span>
            <span>
              <kbd className="font-mono">Enter</kbd> insert
            </span>
            <span>
              <kbd className="font-mono">Esc</kbd> close
            </span>
          </p>
        </div>
      )}
    </>
  );
}
