import { useEffect, useRef, type ReactNode } from "react";

export const chipClass =
  "inline-flex h-4.5 items-center gap-1.25 rounded-full border border-border bg-background px-1.75 text-2xs font-medium whitespace-nowrap text-foreground [&_svg]:stroke-[2.6]";

/** A chip in the status bar that explains itself on a click (mockups E37 and S161); Escape or a click elsewhere closes it. */
export function StatusChip(props: {
  testId: string;
  chip: ReactNode;
  /** Name and width of the explanation. */
  dialog: string;
  width: string;
  open: boolean;
  onOpen: (open: boolean) => void;
  children: ReactNode;
}) {
  const { open, onOpen } = props;
  const box = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onOpen(false);
    const onDown = (e: MouseEvent) => !box.current?.contains(e.target as Node) && onOpen(false);
    window.addEventListener("keydown", onKey);
    window.addEventListener("mousedown", onDown);
    return () => {
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("mousedown", onDown);
    };
  }, [open, onOpen]);
  return (
    <span ref={box} className="relative">
      {/* oxlint-disable-next-line runnel/raw-control -- chip in the status bar */}
      <button
        type="button"
        data-testid={props.testId}
        aria-expanded={open}
        onClick={() => onOpen(!open)}
        className={`${chipClass} cursor-pointer ${open ? "border-ring outline-2 outline-ring/25" : ""}`}
      >
        {props.chip}
      </button>
      {open && (
        <div
          role="dialog"
          aria-label={props.dialog}
          className={`absolute bottom-7 -left-12 z-20 ${props.width} rounded-lg border border-border bg-popover px-4 py-3.5 text-xs text-popover-foreground shadow-lg`}
        >
          {props.children}
          <span aria-hidden="true" className="absolute -bottom-1.25 left-20 size-2.5 rotate-45 border-r border-b border-border bg-popover" />
        </div>
      )}
    </span>
  );
}
