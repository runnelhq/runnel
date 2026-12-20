import type { ReactNode } from "react";

/** A name or value in the text of "Try it". */
export const mono = (t: ReactNode) => <span className="font-mono text-foreground">{t}</span>;
