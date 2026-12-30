import { useEffect, useRef, useState } from "react";
import { renameError } from "./node";

/**
 * Edits the id of an action (mockup E6b): Enter renames, Esc keeps the id; leaving the
 * field renames if the new id is valid.
 */
export function RenameField(props: { id: string; taken: Set<string>; onDone: (id: string | null) => void }) {
  const [value, setValue] = useState(props.id);
  const done = useRef(false);
  const input = useRef<HTMLInputElement>(null);
  // React Flow shows a new node only once it has been measured; focus it as soon as it is visible.
  useEffect(() => {
    let frame = 0;
    let tries = 0;
    const focus = () => {
      const el = input.current;
      if (!el || done.current) return;
      el.focus();
      if (document.activeElement === el) el.select();
      else if (tries++ < 30) frame = requestAnimationFrame(focus);
    };
    focus();
    return () => cancelAnimationFrame(frame);
  }, []);
  const error = renameError(value, props.id, props.taken);
  const finish = (id: string | null) => {
    if (done.current) return;
    done.current = true;
    props.onDone(id === props.id ? null : id);
  };
  return (
    <>
      {/* oxlint-disable-next-line runnel/raw-control -- renames in the node itself */}
      <input
        ref={input}
        aria-label="Action id"
        aria-invalid={error !== null}
        value={value}
        onChange={(e) => setValue(e.target.value.trim())}
        onKeyDown={(e) => {
          e.stopPropagation();
          if (e.key === "Enter" && !error) finish(value);
          else if (e.key === "Escape") finish(null);
        }}
        onBlur={() => finish(error ? null : value)}
        className={
          "nodrag nopan -mt-0.5 -ml-1 block h-5.5 w-26 rounded-sm border bg-background px-1 text-sm font-semibold text-foreground outline-2 " +
          (error ? "border-destructive outline-danger-soft" : "border-ring outline-ring/25")
        }
      />
      <span
        role={error ? "alert" : undefined}
        className="absolute top-15 left-1/2 -translate-x-1/2 rounded-sm border border-border bg-card px-1.5 py-0.5 text-2xs whitespace-nowrap text-muted-foreground shadow-sm"
      >
        {error ? <span className="text-status-failed">✖ {error}</span> : <>Enter: rename · Esc: keep “{props.id}” · letters, digits, - and _</>}
      </span>
    </>
  );
}
