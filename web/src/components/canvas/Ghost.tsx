import { ActionIcon } from "../Icons";

export interface GhostState {
  type: string;
  x: number;
  y: number;
  /** The link the step goes into (mockup E22). */
  link?: string;
  hint?: { text: string; note?: string; blocked?: boolean };
}

/**
 * Preview of an action dropped from the palette: a dashed card on the 8-px grid; over a
 * link with a hint below it (mockup E22).
 */
export function Ghost(props: GhostState & { id: string; color?: string }) {
  const { hint } = props;
  return (
    <>
      {hint && (
        <div
          data-testid="drop-hint"
          className="pointer-events-none absolute max-w-80 rounded-md border border-border bg-popover px-3 py-2 text-xs text-popover-foreground shadow-md"
          style={{ transform: `translate(${props.x}px, ${props.y + 64}px)`, borderColor: hint.blocked ? undefined : "var(--ring)" }}
        >
          <span className="flex items-center gap-1.5 font-medium">
            <span aria-hidden className={hint.blocked ? "text-muted-foreground" : "text-primary"}>
              {hint.blocked ? "ⓘ" : "⊕"}
            </span>
            {hint.text}
          </span>
          {hint.note && <span className="mt-0.5 block text-muted-foreground">{hint.note}</span>}
        </div>
      )}
      <div
        data-testid="drop-preview"
        className="pointer-events-none absolute flex h-13 w-44 items-center gap-2.5 rounded-lg border border-dashed border-node-selected bg-node pr-3 pl-2.5 opacity-70 shadow-md"
        style={{ transform: `translate(${props.x}px, ${props.y}px)` }}
      >
        <span className="grid size-7 shrink-0 place-items-center rounded-md" style={{ background: props.color, color: "var(--rn-tiefe-0)" }}>
          <ActionIcon type={props.type} known />
        </span>
        <span className="min-w-0 leading-tight">
          <span className="block truncate font-semibold">{props.id}</span>
          <span className="block truncate font-mono text-2xs text-muted-foreground">{props.type}</span>
        </span>
      </div>
    </>
  );
}
