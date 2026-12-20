import { useState } from "react";
import { createPortal } from "react-dom";
import { useConnectionTypes, type ConnectionType, type Schema } from "../catalog";
import { blockNameProblem } from "../files";
import type { HelpKind } from "../help";
import { useSchema } from "../reference";
import { ConnectionTypePick } from "./ConnectionTypePick";
import { Dialog } from "./Dialog";
import { HelpPanel } from "./HelpPanel";
import { ConnectionIcon } from "./Icons";

/**
 * "New → Connection" (mockups S39b, E15f and E49): name and type; the types are listed by
 * purpose with a search, the chosen one shows its description, the fields the new file
 * fills in (the required fields with their examples; the form shows the rest) and what
 * Test connection does. "Help" and F1 show the help of the type beside the dialog.
 */
export function NewConnectionDialog(props: {
  /** The folder of the new file ("" for the project folder). */
  dir: string;
  exists: (path: string) => boolean;
  /** The file of another connection with the name of path, if any (names are unique per kind, ADR 0032). */
  sameName: (path: string) => string | undefined;
  onCreate: (path: string, text: string) => Promise<string | null>;
  onCancel: () => void;
}) {
  const schema = useSchema("connection");
  const variants = schema?.properties?.with?.["x-runnel-variants"] ?? {};
  const catalog = useConnectionTypes();
  const [name, setName] = useState("new-connection");
  const [type, setType] = useState("");
  const [query, setQuery] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [help, setHelp] = useState<{ type: string; kind: HelpKind } | null>(null);
  const path = `${props.dir ? props.dir + "/" : ""}${name}.connection.yaml`;
  const other = props.sameName(path);
  const problem = blockNameProblem(name) ?? (props.exists(path) ? `${path} already exists` : other ? `A connection named ${name} already exists: ${other}` : error);
  const create = async () => {
    if (!type || problem) return;
    setError(await props.onCreate(path, connectionTemplate(name, type, variants[type])));
  };
  // The catalog describes the types (E15e); until it is loaded, the schema does.
  const info = (t: string): ConnectionType => {
    const [label, ...rest] = (variants[t]?.description ?? t).split(": ");
    return catalog.get(t) ?? { type: t, label, description: rest.join(": ") };
  };
  const chosen = type ? info(type) : null;
  return (
    <Dialog
      title="New connection"
      form
      wide="xl"
      icon={<ConnectionIcon width={14} height={14} />}
      iconClass="bg-accent text-accent-foreground"
      onCancel={props.onCancel}
      note={type ? undefined : "Choose a type to create the file."}
      actions={[
        { label: "Cancel", onClick: props.onCancel },
        { label: "Create", tone: "primary", disabled: !type || !!problem, onClick: () => void create() },
      ]}
    >
      <div
        onKeyDown={(e) => {
          if (e.key === "F1" && type) {
            e.preventDefault(); // instead of the help of the browser
            setHelp({ type, kind: "connection" });
          }
        }}
      >
        <p className="mt-0 mb-3 text-xs text-muted-foreground">
          A connection holds the address and sign-in of a system in one place; workflows name it with <span className="font-mono">connection:</span>.
        </p>
        <label className="mb-1 block text-xs font-medium" htmlFor="new-connection-name">
          Name
        </label>
        <input
          id="new-connection-name"
          value={name}
          onChange={(e) => {
            setName(e.target.value.trim());
            setError(null);
          }}
          onKeyDown={(e) => e.key === "Enter" && void create()}
          aria-invalid={!!problem}
          className="block h-7.5 w-full rounded-md border border-input bg-background px-2 font-mono text-xs outline-none focus:border-ring focus:outline-2 focus:outline-ring/25"
        />
        <div className={"mt-1 mb-3 text-2xs " + (problem ? "text-destructive" : "text-muted-foreground")}>
          {problem ? `✖ ${problem}` : <>Creates <span className="font-mono">{path}</span></>}
        </div>
        <div className="mb-1 text-xs font-medium">Type</div>
        <ConnectionTypePick
          types={Object.keys(variants).map(info)}
          query={query}
          onQuery={setQuery}
          chosen={chosen}
          onChoose={setType}
          fields={type ? templateFields(name, type, variants[type]) : []}
          onHelp={(t) => setHelp({ type: t, kind: "connection" })}
          onEnter={() => void create()}
        />
      </div>
      {help &&
        createPortal(
          <div className="fixed inset-y-0 right-0 z-[60] flex shadow-lg">
            <HelpPanel target={{ ...help, back: false }} onOpen={(t, kind) => setHelp({ type: t, kind })} onClose={() => setHelp(null)} />
          </div>,
          document.body,
        )}
    </Dialog>
  );
}

/** The required fields of a new connection with their examples; secret: a field of format runnel-secret. */
function templateFields(name: string, type: string, variant: Schema | undefined): { key: string; value: string; secret: boolean }[] {
  // The name is the file name (ADR 0032); it is used for the example of sqlite only.
  return (variant?.required ?? []).map((key) => {
    const s = variant?.properties?.[key];
    let value = s?.examples?.[0] ?? s?.default ?? "";
    if (type === "sqlite" && key === "path") value = `out/${name}.db`;
    return { key, value: String(value), secret: s?.format === "runnel-secret" };
  });
}

/** The text of a new connection: its required fields with their examples. */
export function connectionTemplate(name: string, type: string, variant: Schema | undefined): string {
  const lines = [`kind: Connection`, `apiVersion: runnel/v1`, `type: ${type}`];
  const fields = templateFields(name, type, variant);
  if (fields.length > 0) lines.push("with:", ...fields.map((f) => `  ${f.key}: ${JSON.stringify(f.value)}`));
  return lines.join("\n") + "\n";
}
