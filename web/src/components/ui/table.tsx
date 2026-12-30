import type { HTMLAttributes, KeyboardEvent, ReactNode } from "react";

/**
 * One form for all tables (mockup E55, state "data"): the head 28 px, rows at least 30 px,
 * numbers right and monospace. Lists to choose or open from are grids (HeadRow, Row,
 * GroupRow), tables with columns from the data are a <table> with th and td.
 */

const headLook = "sticky top-0 z-[1] h-7 bg-muted text-muted-foreground ";

/** Head cell of a <table>; data: the name of a field, in its own letters. */
export const th = (data?: boolean) => `${headLook}border-b border-border px-2.5 text-left whitespace-nowrap ${data ? "text-2xs font-semibold" : "label-caps"}`;
export const td = "h-7.5 border-b border-border px-2.5";
export const trHover = "hover:bg-muted";
/** A number: right and monospace. */
export const num = "text-right font-mono text-2xs tabular-nums";

export type Column = string | { label: string; num: true };

/** columns: the classes of the grid, shared with the rows. */
export function HeadRow(props: { columns: string; heads: Column[] }) {
  return (
    <div role="row" className={`${headLook}label-caps grid items-center border-b border-border ${props.columns}`}>
      {props.heads.map((h, i) => (
        <span key={i} role="columnheader" className={typeof h === "string" ? undefined : "text-right"}>
          {typeof h === "string" ? h : h.label}
        </span>
      ))}
    </div>
  );
}

/** A row that a click, Enter or Space opens or chooses; selected only where a row stays chosen. */
export function Row({ columns, selected, onOpen, children, ...rest }: { columns: string; selected?: boolean; onOpen: () => void } & Omit<HTMLAttributes<HTMLDivElement>, "className" | "onClick">) {
  const onKeyDown = (e: KeyboardEvent) => {
    // Not for a button inside the row.
    if (e.target !== e.currentTarget || (e.key !== "Enter" && e.key !== " ")) return;
    e.preventDefault(); // Space would scroll the list
    onOpen();
  };
  return (
    <div
      {...rest}
      role="row"
      tabIndex={0}
      aria-selected={selected}
      onClick={onOpen}
      onKeyDown={onKeyDown}
      className={`grid min-h-7.5 items-center border-b border-border focus-visible:-outline-offset-2 ${selected ? "bg-accent text-accent-foreground" : trHover} ${selected === undefined ? "cursor-pointer" : "cursor-default"} ${columns}`}
    >
      {children}
    </div>
  );
}

/** The title of a group of rows, e.g. a day. */
export function GroupRow(props: { children: ReactNode }) {
  return (
    <div role="row" className="flex h-7 items-center border-b border-border px-4 text-2xs font-semibold text-muted-foreground">
      <span role="cell">{props.children}</span>
    </div>
  );
}
