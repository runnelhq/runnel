import type { ReactNode } from "react";

/** Nothing to show (mockup E55, state "data"): what is missing, what one can do and, if there is one, the button for it. */
export function Empty(props: { title: string; children?: ReactNode; action?: ReactNode; wide?: boolean }) {
  return (
    <div className="grid min-h-0 flex-1 place-items-center overflow-auto px-3.5 py-3 text-center text-xs text-muted-foreground">
      <div className={props.wide ? "max-w-225" : "max-w-115"}>
        <h3 className="m-0 text-sm font-medium text-foreground">{props.title}</h3>
        {props.children && <div className="mt-0.5">{props.children}</div>}
        {props.action && <div className="mt-2.5">{props.action}</div>}
      </div>
    </div>
  );
}
