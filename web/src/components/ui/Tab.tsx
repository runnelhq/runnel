import type { ReactNode } from "react";

/** A tab of a dialog, e.g. a file of a preview; belongs into a role="tablist". */
export function Tab(props: { active: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      role="tab"
      aria-selected={props.active}
      onClick={props.onClick}
      className="inline-flex h-6.5 cursor-pointer items-center gap-1.5 rounded-sm border-0 bg-transparent px-2.5 text-xs text-muted-foreground hover:text-foreground aria-selected:bg-muted aria-selected:font-medium aria-selected:text-foreground"
    >
      {props.children}
    </button>
  );
}
