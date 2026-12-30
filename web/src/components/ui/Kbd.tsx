import type { ReactNode } from "react";

/** The name of a key in a text or at the end of a field (mockup E55). */
export function Kbd(props: { children: ReactNode }) {
  return <kbd className="rounded-sm border border-border bg-background px-1 font-mono text-2xs font-normal text-muted-foreground">{props.children}</kbd>;
}
