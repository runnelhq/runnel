import type { ButtonHTMLAttributes } from "react";
import { CloseIcon } from "./Icons";

/**
 * The sizes of a close button (mockup E53): in the head of a dialog, in the head of a panel,
 * in a row (a message, a list, the tabs of the panel below) and on a chip.
 */
const looks = {
  dialog: ["size-7 rounded-md", 14],
  panel: ["size-6 rounded-md", 14],
  row: ["size-5 rounded-sm", 12],
  chip: ["size-4 rounded-sm", 12],
} as const;

/** A close or remove button: the symbol, a name for screen readers (label), hover with muted. */
export function CloseButton({
  size,
  label,
  className,
  title,
  onMuted,
  ...rest
}: {
  size: keyof typeof looks;
  label: string;
  /** On a background that is muted itself (a hovered row): hover with secondary. */
  onMuted?: boolean;
} & Omit<ButtonHTMLAttributes<HTMLButtonElement>, "type" | "children">) {
  const [box, icon] = looks[size];
  return (
    <button
      type="button"
      aria-label={label}
      title={title ?? label}
      className={`grid shrink-0 cursor-pointer place-items-center border-0 bg-transparent p-0 text-muted-foreground ${onMuted ? "hover:bg-secondary" : "hover:bg-muted"} hover:text-foreground ${box}${className ? " " + className : ""}`}
      {...rest}
    >
      <CloseIcon width={icon} height={icon} />
    </button>
  );
}
