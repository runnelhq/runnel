import type { ReactNode } from "react";
import { ChevronIcon } from "../Icons";

/**
 * The title of something that folds, with its chevron. It is as wide as its text, or with
 * wide a whole row, whose height, sides and text size come from className.
 */
export function Fold(props: { open: boolean; onToggle: () => void; wide?: boolean; className?: string; children: ReactNode }) {
  return (
    <button
      type="button"
      aria-expanded={props.open}
      onClick={props.onToggle}
      className={
        "cursor-pointer items-center gap-1.5 border-0 bg-transparent text-left " + (props.wide ? "flex w-full" : "inline-flex p-0") + (props.className ? " " + props.className : "")
      }
    >
      <ChevronIcon open={props.open} width={12} height={12} className="shrink-0 text-muted-foreground" />
      {props.children}
    </button>
  );
}
