import type { ReactNode } from "react";
import { keyHint } from "../shortcuts";
import type { FieldChange } from "../forms";
import { HelpIcon } from "./Icons";
import { Field, TextInput } from "./properties/controls";
import { Button, IconButton } from "./ui/Button";

/**
 * The head of a file form (mockup E55: one structure for all): tile, name, kind and type, at
 * the right the switch and the help; below it the description as a field.
 */
export function FormHead(props: {
  icon: ReactNode;
  /** Colour of the tile: that of the category. */
  color: string;
  name: string;
  /** Kind and type, e.g. "Connection · SQLite". */
  kind: ReactNode;
  /** Opens the help of the type; its name for the button. */
  help?: { of: string; open: () => void };
  /** At the right, before the help, e.g. the switch of a trigger. */
  children?: ReactNode;
  description?: string;
  placeholder: string;
  onChange: (change: FieldChange) => unknown;
}) {
  const description = props.description ?? "";
  return (
    <>
      <div className="mb-3 flex items-center gap-3">
        <span className="grid size-9 shrink-0 place-items-center rounded-md text-tiefe-0" style={{ background: props.color }}>
          {props.icon}
        </span>
        <div className="min-w-0 flex-1">
          <h2 className="m-0 truncate text-lg leading-tight font-semibold">{props.name}</h2>
          <div className="truncate text-xs text-muted-foreground">{props.kind}</div>
        </div>
        {props.children}
        {props.help && (
          <IconButton label={`Help for ${props.help.of}`} keys={keyHint("help")} onClick={props.help.open}>
            <HelpIcon width={15} height={15} />
          </IconButton>
        )}
      </div>
      <div className="-mx-4">
        <Field label="Description" fieldKey="description">
          {(f) => (
            <TextInput
              {...f}
              value={description}
              placeholder={props.placeholder}
              onCommit={(text) => {
                const v = text.trim();
                if (v !== description) props.onChange({ field: "description", value: v === "" ? null : v });
              }}
            />
          )}
        </Field>
      </div>
    </>
  );
}

/** Instead of the form of a file that cannot be read as one. */
export function NoForm(props: { children: ReactNode }) {
  return (
    <div className="grid flex-1 place-items-center p-8 text-center text-xs text-muted-foreground" role="alert">
      {props.children}
    </div>
  );
}

/** What a choice removed from the file, with Undo (mockups E20, E24). */
export function RemovedNote(props: { className: string; onUndo: () => void; children: ReactNode }) {
  return (
    <div role="status" className={"mx-4 flex items-start gap-2 rounded-sm bg-muted px-2 py-1.5 text-2xs text-muted-foreground " + props.className}>
      ⓘ<span>{props.children}</span>
      <Button small className="ml-auto" onClick={props.onUndo}>
        Undo
      </Button>
    </div>
  );
}
