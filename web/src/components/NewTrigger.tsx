import { useState } from "react";
import { blockNameProblem, folderHint, folderOf } from "../files";
import { useConnections } from "../reference";
import { Dialog } from "./Dialog";
import { TriggerIcon } from "./Icons";
import { splitTarget, targetChoices, targetOptions, TriggerTypeCard, triggerKinds } from "./TriggerForm";
import { FieldLabel, TextField } from "./ui/fields";
import { Select } from "./ui/Select";

/**
 * "New → Trigger" (mockup E20, state "new"): name, type and the workflow or pipeline it
 * starts (by name, ADR 0032); the trigger starts disabled with the required fields of its
 * type, the form shows the rest. An after trigger also asks for the run it waits for (mockup
 * S74d), a mail trigger for the connection of the mailbox (S102b).
 */
export function NewTriggerDialog(props: {
  /** The folder of the new file ("" for the project folder). */
  dir: string;
  /** The files of the project, for the choice of the workflow or pipeline. */
  files: string[];
  exists: (path: string) => boolean;
  /** The file of another trigger with the name of path, if any (names are unique per kind, ADR 0032). */
  sameName: (path: string) => string | undefined;
  onCreate: (path: string, text: string) => Promise<string | null>;
  onCancel: () => void;
}) {
  const [name, setName] = useState("new-trigger");
  const [type, setType] = useState("cron");
  const choices = targetChoices(props.files);
  // Until one is chosen, the first one, also when the files of the project come after the dialog.
  const first = choices[0]?.value ?? "workflow:main";
  const [chosenTarget, setTarget] = useState<string | null>(null);
  const [chosenSource, setSource] = useState<string | null>(null);
  const target = chosenTarget ?? first;
  const source = chosenSource ?? first;
  const mailboxes = useConnections()?.filter((c) => mailboxTypes.includes(c.type));
  const [chosen, setMailbox] = useState<string | null>(null);
  const mailbox = chosen ?? mailboxes?.[0]?.name;
  const [error, setError] = useState<string | null>(null);
  const path = `${props.dir ? props.dir + "/" : ""}${name}.trigger.yaml`;
  const other = props.sameName(path);
  const problem = blockNameProblem(name) ?? (props.exists(path) ? `${path} already exists` : other ? `A trigger named ${name} already exists: ${other}` : error);
  const create = async () => {
    if (problem) return;
    const [kind, targetName] = splitTarget(target);
    setError(await props.onCreate(path, triggerTemplate(name, type, kind, targetName, splitTarget(source), mailbox)));
  };
  return (
    <Dialog
      title="New trigger"
      form
      wide="xl"
      icon={<TriggerIcon width={14} height={14} />}
      iconClass="bg-accent text-accent-foreground"
      onCancel={props.onCancel}
      actions={[
        { label: "Cancel", onClick: props.onCancel },
        { label: "Create", tone: "primary", disabled: !!problem, onClick: () => void create() },
      ]}
    >
      <p className="mt-0 mb-3 text-xs text-muted-foreground">
        A trigger starts a workflow or pipeline while <span className="font-mono">runnel serve</span> or the service runs.
      </p>
      <FieldLabel id="new-trigger-name-label" htmlFor="new-trigger-name">
        Name
      </FieldLabel>
      <TextField
        id="new-trigger-name"
        code
        invalid={!!problem}
        value={name}
        onChange={(e) => {
          setName(e.target.value.trim());
          setError(null);
        }}
        onKeyDown={(e) => e.key === "Enter" && void create()}
      />
      <div className={"mt-1 mb-3 text-2xs " + (problem ? "text-status-failed" : "text-muted-foreground")}>
        {problem ? `✖ ${problem}` : <>Creates <span className="font-mono">{path}</span></>}
      </div>
      <div className="mb-1 text-xs font-medium" id="new-trigger-type">
        Type
      </div>
      <div role="radiogroup" aria-labelledby="new-trigger-type" className="mb-3 grid grid-cols-3 gap-2">
        {triggerKinds.map(([t, label, text]) => (
          <TriggerTypeCard key={t} type={t} label={label} text={text} checked={t === type} onClick={() => setType(t)} />
        ))}
      </div>
      <div className={type === "after" || type === "mail" ? "grid grid-cols-2 gap-3" : ""}>
        {type === "after" && (
          <div>
            <FieldLabel id="new-trigger-source-label" htmlFor="new-trigger-source">
              Wait for
            </FieldLabel>
            <Select id="new-trigger-source" labelledBy="new-trigger-source-label" value={source} disabled={choices.length === 0} options={targetOptions(choices)} onChange={setSource} />
            <div className="mt-1 text-2xs text-muted-foreground">Starts after each run of it that succeeded</div>
          </div>
        )}
        {type === "mail" && (
          <div>
            <FieldLabel id="new-trigger-mailbox-label" htmlFor="new-trigger-mailbox">
              Connection
            </FieldLabel>
            <Select
              id="new-trigger-mailbox"
              labelledBy="new-trigger-mailbox-label"
              value={mailbox ?? ""}
              placeholder="None yet"
              disabled={!mailbox}
              options={(mailboxes ?? []).map((c) => ({ value: c.name, label: c.name, hint: [folderHint(folderOf(c.file)), c.type].filter(Boolean).join(" · ") }))}
              onChange={setMailbox}
            />
            <div className="mt-1 text-2xs text-muted-foreground">
              {mailbox || !mailboxes ? (
                <>
                  Moves mails to <span className="font-mono">{doneFolder}</span> after a successful run
                </>
              ) : (
                "Needs a connection of type imap or m365; choose it in the form later"
              )}
            </div>
          </div>
        )}
        <div>
          <FieldLabel id="new-trigger-target-label" htmlFor="new-trigger-target">
            Starts
          </FieldLabel>
          <Select id="new-trigger-target" labelledBy="new-trigger-target-label" value={target} disabled={choices.length === 0} options={targetOptions(choices)} onChange={setTarget} />
        </div>
      </div>
      <p className="mt-3 mb-0 text-2xs text-muted-foreground">Starts disabled; enable it in the form when it fits.</p>
    </Dialog>
  );
}

/** The connection types with a mailbox, and the folder a new mail trigger moves mails to (ADR 0037). */
const mailboxTypes = ["imap", "m365"];
const doneFolder = "INBOX/Done";

/**
 * The text of a new trigger: disabled, with the required fields of its type; the name is the file name (ADR 0032);
 * source is the run an after trigger waits for, mailbox the connection of a mail trigger.
 */
export function triggerTemplate(name: string, type: string, kind: "workflow" | "pipeline", target: string, source?: ["workflow" | "pipeline", string], mailbox?: string): string {
  const with_: Record<string, string> = {
    cron: '  schedule: "0 2 * * 1-5"\n',
    interval: "  every: 1h\n",
    file: "  folder: inbox\n  pattern: \"*.csv\"\n",
    http: `  method: POST\n  path: /hooks/${name}\n  auth:\n    token: \${secret:${name}-token}\n`,
    after: source ? `  ${source[0]}: ${source[1]}\n` : "",
    mail: `${mailbox ? `  connection: ${mailbox}\n` : ""}  moveTo: ${doneFolder}\n`,
  };
  return `kind: Trigger\napiVersion: runnel/v1\ntype: ${type}\n${kind}: ${target}\nenabled: false\nwith:\n${with_[type]}`;
}
