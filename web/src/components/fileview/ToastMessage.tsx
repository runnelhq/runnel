import { useEffect, useState } from "react";
import { openFile } from "../../reference";
import { UndoIcon } from "../Icons";
import { SmallButton } from "./controls";
import type { Toast } from "./types";

/** The message at the bottom of the canvas; it goes away after 6 seconds. */
export function useToast() {
  const [toast, setToast] = useState<Toast | null>(null);
  useEffect(() => {
    if (!toast) return;
    const t = setTimeout(() => setToast(null), 6000);
    return () => clearTimeout(t);
  }, [toast]);
  return [toast, setToast] as const;
}

/** A message at the bottom of the canvas (E6a, E16), with ✔ or ✖ and "Undo" when the change can be undone. */
export function ToastMessage(props: { toast: Toast; onUndo: () => void }) {
  const { toast } = props;
  return (
    <div
      role="status"
      className={
        "absolute bottom-5 left-1/2 inline-flex min-h-9 w-max max-w-[min(560px,calc(100%-2rem))] -translate-x-1/2 items-center gap-3 rounded-lg border border-border bg-card py-1.5 pl-3.5 shadow-md " +
        (toast.undo || toast.open ? "pr-1.5" : "pr-3.5")
      }
    >
      {toast.status && (
        <span
          aria-hidden
          className={"grid size-4.5 shrink-0 place-items-center rounded-full text-[10px] font-bold " + (toast.status === "ok" ? "bg-success" : "bg-destructive")}
          style={{ color: "var(--rn-tiefe-0)" }}
        >
          {toast.status === "ok" ? "✔" : "✖"}
        </span>
      )}
      <span className="flex-1">
        {toast.text}
        {toast.detail && <span className="text-xs text-muted-foreground"> · {toast.detail}</span>}
      </span>
      {toast.open && <SmallButton onClick={() => openFile(toast.open!.path)}>{toast.open.label}</SmallButton>}
      {toast.undo && (
        <SmallButton onClick={props.onUndo}>
          <UndoIcon width={14} height={14} />
          Undo
        </SmallButton>
      )}
    </div>
  );
}
