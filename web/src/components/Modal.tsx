import { useEffect, useEffectEvent, useRef, type HTMLAttributes, type ReactNode, type Ref } from "react";
import { topModal, useReturnFocus } from "./returnFocus";

/**
 * The frame of every modal dialog: backdrop, role, Escape and a click on the backdrop
 * cancel, and the focus goes back to where it was. Tab stays inside (keepFocusInDialog).
 * Size, layout and the first focus belong to the dialog.
 */
export function Modal(props: {
  /** Name of the dialog; labelledBy instead if a heading in it has the name. */
  label?: string;
  labelledBy?: string;
  /** alertdialog: a question the user must answer. */
  role?: "dialog" | "alertdialog";
  onCancel: () => void;
  /** Size and layout of the box. */
  className: string;
  /** At the top instead of in the middle, for lists that change their height. */
  top?: boolean;
  boxRef?: Ref<HTMLDivElement>;
  onKeyDown?: HTMLAttributes<HTMLDivElement>["onKeyDown"];
  onKeyDownCapture?: HTMLAttributes<HTMLDivElement>["onKeyDownCapture"];
  children: ReactNode;
}) {
  useReturnFocus();
  const backdrop = useRef<HTMLDivElement>(null);
  const cancel = useEffectEvent(props.onCancel);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      // Esc handled inside, e.g. by a menu or the help beside the dialog, does not cancel it;
      // with a dialog above this one, the key belongs to that one.
      if (e.key !== "Escape" || e.defaultPrevented || !backdrop.current?.contains(topModal())) return;
      e.preventDefault();
      cancel();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  return (
    <div
      ref={backdrop}
      className={"fixed inset-0 z-50 bg-tiefe-950/45" + (props.top ? "" : " grid place-items-center")}
      onMouseDown={(e) => e.target === e.currentTarget && props.onCancel()}
    >
      <div
        ref={props.boxRef}
        role={props.role ?? "dialog"}
        aria-modal="true"
        aria-label={props.label}
        aria-labelledby={props.labelledBy}
        className={"rounded-xl border border-border shadow-lg " + props.className}
        onKeyDown={props.onKeyDown}
        onKeyDownCapture={props.onKeyDownCapture}
      >
        {props.children}
      </div>
    </div>
  );
}
