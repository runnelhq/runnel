import type { ButtonHTMLAttributes, ReactNode, Ref } from "react";
import { tip } from "./Tooltip";

type ButtonAttributes = Omit<ButtonHTMLAttributes<HTMLButtonElement>, "title">;

interface Common extends ButtonAttributes {
  ref?: Ref<HTMLButtonElement>;
  tooltip?: string;
  /** The shortcut, shown in the tooltip. */
  keys?: string;
  /** Not possible now, for a reason in the tooltip: unlike disabled, it keeps the focus, so that the keyboard can read it. */
  blocked?: boolean;
}

/** What all buttons share: a blocked one does nothing. */
function attributes({ tooltip, keys, blocked, onClick, ...rest }: Omit<Common, "className" | "children">) {
  return { type: "button", ...rest, ...tip(tooltip, keys), "aria-disabled": blocked || undefined, onClick: blocked ? undefined : onClick } as const;
}

const base =
  "inline-flex shrink-0 cursor-pointer items-center justify-center border font-medium whitespace-nowrap disabled:cursor-default disabled:opacity-50 aria-disabled:cursor-default aria-disabled:opacity-50 ";

const kinds = {
  /** The one next step, at most one per place. */
  primary: "border-transparent bg-primary text-primary-foreground focus-visible:outline-offset-2 enabled:not-aria-disabled:hover:bg-[color-mix(in_srgb,var(--primary)_88%,var(--foreground))]",
  /** Everything else. */
  secondary: "border-input bg-background text-foreground enabled:not-aria-disabled:hover:bg-muted",
  /** In heads and rows, without a frame. */
  ghost: "border-transparent bg-transparent text-muted-foreground enabled:not-aria-disabled:hover:bg-muted enabled:not-aria-disabled:hover:text-foreground",
  /** Removes or stops something. */
  danger: "border-destructive bg-background text-status-failed enabled:not-aria-disabled:hover:bg-danger-soft",
  /** Adds an entry to a list. */
  link: "border-transparent bg-transparent text-primary enabled:not-aria-disabled:hover:underline",
} as const;

/** A toggle that is on. */
const pressedLook = "border-primary bg-accent text-accent-foreground";
/** The same without a frame, for ghost buttons with a text (mockup E58). */
const pressedGhost = "border-transparent bg-accent text-accent-foreground";

export type ButtonKind = keyof typeof kinds;

const Spinner = () => <span className="block size-2.5 animate-spin rounded-full border-2 border-current border-r-transparent motion-reduce:animate-none" />;

export type ButtonProps = Common & {
  kind?: ButtonKind;
  small?: boolean;
  icon?: ReactNode;
  /** At work: a turning circle instead of the icon. */
  busy?: boolean;
  /** Makes it a toggle. */
  pressed?: boolean;
};

/** A button with a text (mockup E55): 30 px in bars, forms and dialogs, small (24 px) in panels, tables and messages. */
export function Button({ kind = "secondary", small, icon, busy, pressed, className, children, ...rest }: ButtonProps) {
  const padding = kind === "link" ? "px-0.5" : small ? "px-2" : "px-3";
  return (
    <button {...attributes({ ...rest, blocked: rest.blocked || busy })} aria-pressed={pressed} className={`${base}rounded-md text-xs ${small ? "h-6 gap-1" : "h-7.5 gap-1.5"} ${padding} ${!pressed ? kinds[kind] : kind === "ghost" ? pressedGhost : pressedLook}${className ? " " + className : ""}`}>
      {busy ? <Spinner /> : icon}
      {children}
    </button>
  );
}

/** A link in a sentence that does something in the editor, e.g. opens a file. */
export function TextButton({ mono, className, children, ...rest }: Common & { mono?: boolean }) {
  return (
    <button {...attributes(rest)} className={`cursor-pointer border-0 bg-transparent p-0 text-primary underline underline-offset-2 ${mono ? "font-mono text-2xs" : ""}${className ? " " + className : ""}`}>
      {children}
    </button>
  );
}

const onMutedLook = "border-transparent bg-transparent text-muted-foreground enabled:hover:bg-secondary enabled:hover:text-foreground";

/** 16 only on a chip, which is 20 px high itself. */
const sizes = { 30: "size-7.5 rounded-md", 24: "size-6 rounded-sm", 20: "size-5 rounded-sm", 16: "size-4 rounded-sm" } as const;

export type IconButtonProps = Common & {
  label: string;
  size?: keyof typeof sizes;
  framed?: boolean;
  /** Makes it a toggle. */
  pressed?: boolean;
  /** The symbol itself shows whether it is on, e.g. the switches of the layout. */
  quiet?: boolean;
  /** On a background that is muted itself (a hovered row): hover with secondary. */
  onMuted?: boolean;
};

/** A button with only a symbol: its name is the tooltip as well. 30 px in bars and dialogs, 24 in the head of a panel, 20 in a row. */
export function IconButton({ label, size = 24, framed, pressed, quiet, onMuted, className, children, ...rest }: IconButtonProps) {
  const look = pressed && !quiet ? pressedLook : framed ? kinds.secondary : onMuted ? onMutedLook : kinds.ghost;
  return (
    <button
      {...attributes({ tooltip: label, ...rest })}
      aria-label={label}
      aria-pressed={pressed}
      className={`${base}p-0 ${sizes[size]} ${look}${className ? " " + className : ""}`}
    >
      {children}
    </button>
  );
}
