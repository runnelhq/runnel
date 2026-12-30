import type { ReactNode } from "react";
import { tip } from "./Tooltip";

export interface ViewOption<T extends string> {
  value: T;
  label: ReactNode;
  icon?: ReactNode;
  tooltip?: string;
  /** Not possible now; with a tooltip for the reason, the button keeps the focus, so that the keyboard can read it. */
  disabled?: boolean;
}

/**
 * Two to four choices beside each other, one of them is on (mockup E55), e.g. the views of a
 * file. radio: a value of a form (radiogroup) instead of buttons that switch something.
 */
export function Views<T extends string>(props: {
  label?: string;
  labelledBy?: string;
  describedBy?: string;
  value: T | undefined;
  options: ViewOption<T>[];
  radio?: boolean;
  disabled?: boolean;
  /** all: the whole width in equal parts; text: the whole width, each as wide as its text needs. */
  fill?: "all" | "text";
  onChange: (value: T) => void;
}) {
  const layout = props.fill === "all" ? "flex-1" : props.fill === "text" ? "flex-auto" : "";
  return (
    <div
      role={props.radio ? "radiogroup" : "group"}
      aria-label={props.label}
      aria-labelledby={props.labelledBy}
      aria-describedby={props.describedBy}
      className={(props.fill ? "flex" : "inline-flex") + " h-7.5 shrink-0 gap-0.5 rounded-md border border-border bg-muted p-0.5"}
    >
      {props.options.map((o) => {
        const on = o.value === props.value;
        return (
          <button
            key={o.value}
            type="button"
            {...(props.radio ? { role: "radio", "aria-checked": on } : { "aria-pressed": on })}
            {...tip(o.tooltip)}
            disabled={props.disabled || (o.disabled && !o.tooltip)}
            aria-disabled={o.disabled || undefined}
            onClick={() => !on && !o.disabled && props.onChange(o.value)}
            className={
              "inline-flex cursor-pointer items-center justify-center gap-1.25 rounded-sm border-0 px-2 text-xs whitespace-nowrap disabled:cursor-default disabled:opacity-50 aria-disabled:cursor-default aria-disabled:opacity-50 " +
              (on ? "bg-background font-medium text-foreground shadow-sm " : "bg-transparent text-muted-foreground enabled:not-aria-disabled:hover:text-foreground ") +
              layout
            }
          >
            {o.icon}
            {o.label}
          </button>
        );
      })}
    </div>
  );
}
