import { useLayoutEffect, useState, type ReactNode } from "react";
import { ChevronIcon } from "./Icons";

/**
 * A section of a file form (connections, triggers, environments, project.yaml; mockups S39b
 * and E20): a click on its title folds it. A folded section keeps what was entered in it.
 */
export function FormSection(props: {
  title: string;
  count?: number;
  /** Shown beside the title while the section is folded, e.g. the names of its fields. */
  summary?: string;
  right?: ReactNode;
  defaultOpen?: boolean;
  /** Opens the section whenever it changes (and is not 0), e.g. the number of its problems. */
  reveal?: number;
  children: ReactNode;
}) {
  const [open, setOpen] = useState(props.defaultOpen ?? true);
  // The fields are only built once the section has been open.
  const [built, setBuilt] = useState(open);
  if (open && !built) setBuilt(true);
  useLayoutEffect(() => {
    if (props.reveal) setOpen(true);
  }, [props.reveal]);
  return (
    <section className="border-t border-border pt-2.5 pb-1" aria-label={props.title}>
      <h3 className="m-0 mb-2 flex items-center gap-1.5 text-sm font-semibold">
        <button
          type="button"
          aria-expanded={open}
          onClick={() => setOpen(!open)}
          className={"-ml-1 inline-flex cursor-pointer items-center gap-1.5 border-0 bg-transparent p-0 text-sm " + (open ? "font-semibold" : "font-medium text-muted-foreground")}
        >
          <ChevronIcon open={open} width={12} height={12} className="text-muted-foreground" />
          {props.title}
        </button>
        {props.count !== undefined && <span className="text-2xs font-normal text-muted-foreground">{props.count}</span>}
        {!open && props.summary && <span className="min-w-0 truncate text-2xs font-normal text-muted-foreground">{props.summary}</span>}
        {props.right}
      </h3>
      {built && (
        <div className="-mx-4" hidden={!open}>
          {props.children}
        </div>
      )}
    </section>
  );
}
